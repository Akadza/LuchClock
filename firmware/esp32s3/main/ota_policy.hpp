#pragma once
#include <atomic>
#include <cstdint>
#include <cstddef>
#include <cstring>

namespace bench::ota {
inline constexpr char targetProfile[]="luchclock-esp32s3-v1";
inline constexpr unsigned sector=4096, maxImage=8*1024*1024, deadlineMs=60000;
inline constexpr unsigned pollMs=15000, reportMs=5000, verifyMs=12000, stableMs=1000;
inline constexpr unsigned manifestMagic=0x4c4f5401;
inline bool same(const char* a,const char* b) { return a && b && std::strcmp(a,b)==0; }
template<std::size_t N> bool copy(char (&out)[N],const char* in) {
    if (!in || std::strlen(in)>=N) return false;
    std::strcpy(out,in);
    return true;
}
template<std::size_t N> bool digest(const char (&a)[N]) {
    return a[N-1]==0 && std::strspn(a,"0123456789abcdef")==N-1 && std::strspn(a,"0")!=N-1;
}
inline bool version(const char (&v)[32]) {
    constexpr char alphabet[]="0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz";
    return v[0] && !v[31] && std::strchr(alphabet,v[0]) &&
        std::strspn(v,"0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz._+-")==std::strlen(v);
}
enum class Phase : std::uint8_t { Download, Verify, Restart, Done, Failed, Rollback };
inline const char* state(Phase p) {
    switch (p) {
        case Phase::Download:return "downloading";
        case Phase::Verify:return "verifying";
        case Phase::Restart:return "rebooting";
        case Phase::Done:return "succeeded";
        case Phase::Failed:return "failed";
        case Phase::Rollback:return "rolled_back";
    }
    return "";
}
inline bool terminal(Phase p) { return p==Phase::Done || p==Phase::Failed || p==Phase::Rollback; }
struct Image {
    char id[33]{}, sha[65]{}, elf[65]{}, key[65]{}, firmware[32]{}, idf[32]{};
    std::uint32_t size{}, security{};
    bool valid() const {
        return digest(id) && digest(sha) && digest(elf) && digest(key) && version(firmware) &&
            version(idf) && size>=2*sector && size<=maxImage && size%sector==0;
    }
    bool fits(const char* installed,const char* expectedKey,unsigned slot,unsigned secure) const {
        return valid() && !same(elf,installed) && same(key,expectedKey) && size<=slot && security==secure;
    }
};
struct Job {
    std::uint32_t magic=manifestMagic;
    Image image{};
    char original[65]{}, code[32]{};
    std::uint32_t sequence{}, bytes{};
    Phase phase=Phase::Download;
    bool valid() const {
        return magic==manifestMagic && image.valid() && digest(original) && !same(original,image.elf) &&
            sequence>0 && sequence<UINT32_MAX && *state(phase) && bytes<=image.size &&
            (bytes==image.size || phase==Phase::Download || phase==Phase::Failed) &&
            ((phase==Phase::Failed || phase==Phase::Rollback) ? version(code) : !code[0]);
    }
    bool advance(Phase next,unsigned written,const char* why="") {
        if (terminal(phase) || written<bytes || written>image.size || sequence>=UINT32_MAX-1 ||
            (next==Phase::Download && phase!=Phase::Download) ||
            (next==Phase::Verify && phase!=Phase::Download) ||
            (next==Phase::Restart && phase!=Phase::Verify) ||
            ((next==Phase::Done || next==Phase::Rollback) && phase!=Phase::Restart)) return false;
        Job tmp=*this;
        if (!copy(tmp.code,why)) return false;
        tmp.phase=next;
        tmp.bytes=written;
        ++tmp.sequence;
        if (!tmp.valid()) return false;
        *this=tmp;
        return true;
    }
    bool receipt(const char* id,const char* serverState,unsigned seq) const {
        return same(id,image.id) && terminal(phase) &&
            ((same(serverState,state(phase)) && seq==sequence) || (same(serverState,"resolved") && seq<=sequence));
    }
};
static_assert(sizeof(Job)==416 && offsetof(Job,sequence)==404 && offsetof(Job,phase)==412,
              "OTA NVS v1 layout changed, provide forward and rollback migration first");

// Only the actuator owner can turn a request into an exclusive grant.
// Releasing from the worker cannot accidentally resurrect an old grant.
class Interlock {
    enum class Gate { Open, Request, Locked };
    std::atomic<Gate> gate_{Gate::Open};
    std::atomic_bool available_{false};
public:
    bool control(bool idle) {
        available_.store(idle);
        auto expected=Gate::Request;
        if (idle) gate_.compare_exchange_strong(expected,Gate::Locked);
        return locked();
    }
    bool ready() const { return available_.load(); }
    void request() { gate_.store(Gate::Request); }
    void inhibit() { gate_.store(Gate::Locked); }
    void release() { gate_.store(Gate::Open); }
    bool locked() const { return gate_.load()==Gate::Locked; }
    bool safe() const { return locked() && ready(); }
};
enum class Recovery { Refuse, Confirm, Success, Failure, Reverted, RetryTerminal };
inline Recovery recover(const Job& j,const char* elf,bool selected,bool pending,bool confirmed,bool reverted) {
    if (!j.valid() || !selected) return Recovery::Refuse;
    if (same(elf,j.image.elf)) {
        if (j.phase==Phase::Restart && pending) return Recovery::Confirm;
        if (!pending && confirmed) {
            if (j.phase==Phase::Restart) return Recovery::Success;
            if (j.phase==Phase::Done) return Recovery::RetryTerminal;
        }
    } else if (same(elf,j.original) && !pending) {
        if (j.phase==Phase::Done) return Recovery::Refuse;
        if (terminal(j.phase)) return Recovery::RetryTerminal;
        return j.phase==Phase::Restart && reverted ? Recovery::Reverted : Recovery::Failure;
    }
    return Recovery::Refuse;
}
}
