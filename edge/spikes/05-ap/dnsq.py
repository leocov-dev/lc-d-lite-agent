"""Minimal DNS A-record query (no dig on the device). Usage: dnsq.py <server> <name>..."""
import random
import socket
import struct
import sys


def query(server, name):
    qid = random.randint(0, 0xFFFF)
    q = struct.pack(">HHHHHH", qid, 0x0100, 1, 0, 0, 0)
    q += b"".join(bytes([len(p)]) + p.encode() for p in name.split(".")) + b"\0"
    q += struct.pack(">HH", 1, 1)
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.settimeout(3)
    s.sendto(q, (server, 53))
    r, _ = s.recvfrom(512)
    an = struct.unpack(">H", r[6:8])[0]
    if not an:
        return "no answer"
    # Last 4 bytes of the first A answer (no compression edge cases needed here).
    return socket.inet_ntoa(r[-4:])


for n in sys.argv[2:]:
    try:
        print(f"dns {n} -> {query(sys.argv[1], n)}")
    except Exception as e:
        print(f"dns {n} -> error {e}")
