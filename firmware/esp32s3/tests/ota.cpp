#include <initializer_list>
#include "check.hpp"
#include "../main/ota_policy.hpp"
#ifdef LUCH_TEST_OTA_JSON
#include "../main/ota_codec.hpp"
#endif
using namespace bench::ota;
namespace {
template<std::size_t N> void fill(char (&s)[N],char c) {
    std::memset(s,c,N-1);
    s[N-1]=0;
}
Job sample() {
    Job j{};
    fill(j.image.id,'1');
    fill(j.original,'2');
    fill(j.image.sha,'3');
    fill(j.image.elf,'4');
    fill(j.image.key,'5');
    CHECK(copy(j.image.firmware,"2.0.0-rc.3"));
    CHECK(copy(j.image.idf,"v6.1.1"));
    j.image.size=4096*512;
    j.image.security=3;
    return j;
}
void interlock() {
    Interlock gate;
    CHECK(!gate.safe() && !gate.locked());
    CHECK(!gate.control(true));
    gate.request();
    CHECK(!gate.safe() && !gate.control(false)); // a command started in the meantime
    CHECK(gate.control(true) && gate.safe());
    CHECK(gate.control(false) && !gate.safe()); // sensor lost, still exclude commands
    gate.release();
    CHECK(!gate.control(true));
    gate.request();
    gate.release();
    CHECK(!gate.control(true)); // expired request cannot become a grant
    gate.inhibit();
    CHECK(gate.locked() && gate.control(false));
}
void manifest() {
    auto j=sample();
    auto& img=j.image;
    CHECK(img.fits(j.original,img.key,img.size,3));
    CHECK(!img.fits(j.original,img.key,img.size-1,3));
    CHECK(!img.fits(j.original,img.key,img.size,4));
    CHECK(!img.fits(img.elf,img.key,img.size,3));
    CHECK(!img.fits(j.original,img.sha,img.size,3));
    img.size--;
    CHECK(!img.valid());
    img.size=4096;
    CHECK(!img.valid());
    img.size=maxImage+sector;
    CHECK(!img.valid());
    img.size=maxImage;
    CHECK(img.valid());
    fill(img.sha,'0');
    CHECK(!img.valid());
    fill(img.sha,'a');
    fill(img.elf,'X');
    CHECK(!img.valid());
    fill(img.elf,'f');
    CHECK(copy(img.firmware,"foo\""));
    CHECK(!img.valid());
    std::memset(img.firmware,'x',sizeof(img.firmware));
    CHECK(!img.valid());
}
void cutPower() {
    auto j=sample();
    CHECK(!j.valid() && !j.advance(Phase::Done,j.image.size));
    CHECK(j.advance(Phase::Download,0) && j.valid());
    CHECK(j.advance(Phase::Download,sector));
    CHECK(!j.advance(Phase::Download,sector-1));
    CHECK(!j.advance(Phase::Verify,sector));
    CHECK(!j.advance(Phase::Restart,j.image.size));
    CHECK(!j.advance(Phase::Failed,j.bytes));
    CHECK(j.advance(Phase::Verify,j.image.size));
    CHECK(!j.advance(Phase::Download,j.bytes));
    CHECK(recover(j,j.image.elf,true,true,false,false)==Recovery::Refuse);
    CHECK(recover(j,j.original,true,false,true,false)==Recovery::Failure);
    CHECK(j.advance(Phase::Restart,j.bytes));
    const auto& target=j.image.elf;
    CHECK(recover(j,target,false,true,false,false)==Recovery::Refuse);
    CHECK(recover(j,j.image.sha,true,true,false,false)==Recovery::Refuse);
    CHECK(recover(j,target,true,true,false,false)==Recovery::Confirm);
    CHECK(recover(j,target,true,false,false,false)==Recovery::Refuse);
    CHECK(recover(j,target,true,false,true,false)==Recovery::Success);
    CHECK(recover(j,j.original,true,false,true,false)==Recovery::Failure);
    CHECK(recover(j,j.original,true,false,true,true)==Recovery::Reverted);
    CHECK(!j.receipt(j.image.id,"resolved",0));
    auto fallback=j;
    CHECK(fallback.advance(Phase::Rollback,j.bytes,"boot_rollback"));
    CHECK(fallback.receipt(j.image.id,"rolled_back",fallback.sequence));
    CHECK(j.advance(Phase::Done,j.bytes));
    CHECK(!j.advance(Phase::Done,j.bytes));
    CHECK(recover(j,target,true,false,true,false)==Recovery::RetryTerminal);
    CHECK(recover(j,j.original,true,false,true,false)==Recovery::Refuse);
    CHECK(j.receipt(j.image.id,"succeeded",j.sequence));
    CHECK(!j.receipt(j.image.id,"succeeded",j.sequence-1));
    CHECK(!j.receipt(j.image.id,"failed",j.sequence));
    CHECK(!j.receipt("bad","resolved",0));
    CHECK(j.receipt(j.image.id,"resolved",0));
    j.magic=0;
    CHECK(recover(j,target,true,false,true,false)==Recovery::Refuse);
}
#ifdef LUCH_TEST_OTA_JSON
void codec() {
    Job j=sample();
    auto& i=j.image;
    char data[1500];
    CHECK(format(data,R"({"protocol_version":1,"job":{"job_id":"%s","state":"offered","ack_sequence":0,"download_path":"/api/v1/controllers/clock-3/ota/jobs/%s/image","release":{"sha256":"%s","firmware_version":"%s","size_bytes":%u,"secure_version":3,"elf_sha256":"%s","idf_version":"v6.1.1","profile":"luchclock-esp32s3-v1","signing_key_sha256":"%s"}}})",i.id,i.id,i.sha,i.firmware,unsigned(i.size),i.elf,i.key));
    auto* v=cJSON_ParseWithOpts(data,nullptr,1);
    Image result{};
    CHECK(v1reply(v));
    CHECK(!offer(field(v,"job"),"clock-2",result));
    CHECK(offer(field(v,"job"),"clock-3",result));
    CHECK(result.fits(j.original,i.key,i.size,3));
    cJSON_Delete(v);
    CHECK(j.advance(Phase::Download,0));
    CHECK(format(data,R"({"protocol_version":1,"job_id":"%s","ack_sequence":1,"state":"downloading"})",i.id));
    v=cJSON_ParseWithOpts(data,nullptr,1);
    CHECK(acknowledged(j,v,false));
    CHECK(!acknowledged(j,v,true));
    CHECK(j.advance(Phase::Download,1) && !acknowledged(j,v,false));
    cJSON_Delete(v);
    for (auto bad:{"-1","1.5","4294967296","null","\"1\""}) {
        CHECK(format(data,"{\"n\":%s}",bad));
        v=cJSON_ParseWithOpts(data,nullptr,1);
        std::uint32_t n=0;
        CHECK(!number(v,"n",n));
        cJSON_Delete(v);
    }
}
#endif
}
int main() {
    interlock();
    manifest();
    cutPower();
#ifdef LUCH_TEST_OTA_JSON
    codec();
#endif
    std::puts("PASS OTA lock, admission, interrupted writes, rollback, ACK and receipts");
}
