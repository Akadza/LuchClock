# M66 serial data
All timestamps are micros() modulo 2^32, all printed timestamps, masks and IDs hex.
M66FAIL: Pool61 fail ID, failUs, caller, busy, ageKnown, matched, actualFree, flags, class, queueValid, queueMask, queueOther, postFailureQueueReadStartUs.
M66PKT: fail ID, slot (-1 = attempted packet), generation, allocUs, valid, EtherType, total Ethernet length (decimal), group, IP protocol (decimal), IPv4 ID, source port, destination port, TCP flags.
M66MORE: fail ID, slot, IPv4 source/dest (hex network order), ICMP type/code, quoted protocol/ID/ports, ARP opcode (all hex).
valid bits: 0=L2,1=IPv4,2=ports,3=ICMP,4=quoted IPv4,5=quoted ports,6=ARP,7=IPv6,8=TCP flags. Unset means unknown. Packet meta valid=0 does not establish a protocol. Unmatched slots are unknown. Group 0 individual,1 multicast,2 broadcast,3 unknown (ignore if L2 absent).
M66FAIL plus 18 packet lines is complete; M66STAT counts captured/attempted-drained/missed/write errors. The queue is a post-failure sample, not the exact instant of allocation failure. No private packet data in GitHub.
