#!/usr/bin/env python3
"""Read QEMU cpu traces of one amd64 function against its nyanjit listing.

Trace with one instruction per block, filtered to the function's code:
  QEMU_LOG=cpu,nochain QEMU_ONE_INSN_PER_TB=1 QEMU_LOG_FILENAME=trace.log \
  QEMU_DFILTER=0xBASE+0xSIZE qemu-x86_64 ...
BASE is the function's load address in that process: check that the trace
has RIP lines at all before reading it (a wrong code copy traces nothing).
The listing is `Unit.Listing()` text: "<hex offset> <instruction>" per line.

  amd64trace.py steps LISTING TRACE BASE [FROM_OFFSET]
      every executed instruction with the general registers before it
  amd64trace.py stores LISTING_A TRACE_A BASE_A LISTING_B TRACE_B BASE_B
      the first memory store whose address or value differs between two
      runs; compare a good and a bad build of the same input. Stores within
      STACK_WINDOW of RSP are skipped: frame layouts differ between builds.
"""
import re
import signal
import sys

STACK_WINDOW = 0x10000

REG = re.compile(r'(R[A-Z0-9]+)\s*=([0-9a-f]+)')
LOW32 = {'EAX': 'RAX', 'EBX': 'RBX', 'ECX': 'RCX', 'EDX': 'RDX', 'ESI': 'RSI', 'EDI': 'RDI', 'EBP': 'RBP', 'ESP': 'RSP'}
LOW16 = {'AX': 'RAX', 'BX': 'RBX', 'CX': 'RCX', 'DX': 'RDX', 'SI': 'RSI', 'DI': 'RDI',
         'AL': 'RAX', 'BL': 'RBX', 'CL': 'RCX', 'DL': 'RDX', 'SIL': 'RSI', 'DIL': 'RDI'}
SHOWN = ['RAX', 'RBX', 'RCX', 'RDX', 'RSI', 'RDI', 'R8', 'R9', 'R10', 'R11', 'R12', 'R13', 'R14', 'R15']


def listing(path):
    out = {}
    for line in open(path):
        parts = line.split(None, 1)
        if len(parts) == 2:
            try:
                out[int(parts[0], 16)] = parts[1].strip()
            except ValueError:
                pass
    return out


def steps(path, base):
    regs, out = {}, []
    for line in open(path):
        for m in REG.finditer(line):
            regs[m.group(1).strip()] = int(m.group(2), 16)
        if line.startswith('RIP'):
            out.append((regs['RIP'] - base, dict(regs)))
    if not out:
        sys.exit(f'{path}: no RIP lines; wrong base or filter?')
    return out


def checked(lst, trace, path):
    known = sum(1 for off, _ in trace if off in lst)
    if known < 0.9 * len(trace):
        sys.exit(f'{path}: only {known} of {len(trace)} steps are at listing offsets; wrong base or listing?')
    return trace


def value(name, r):
    n = name.upper()
    if n in r:
        return r[n]
    if n in LOW32:
        return r[LOW32[n]] & 0xffffffff
    if n in LOW16:
        return r[LOW16[n]] & (0xff if n.endswith('L') else 0xffff)
    m = re.match(r'R(\d+)([DWB]?)$', n)
    if m:
        return r['R' + m.group(1)] & {'D': 0xffffffff, 'W': 0xffff, 'B': 0xff, '': (1 << 64) - 1}[m.group(2)]
    raise KeyError(name)


def stores(lst, trace):
    out = []
    for off, r in trace:
        m = re.match(r'mov (dword|qword|word|byte) ptr \[([^\]]+)\], (\S+)', lst.get(off, ''))
        if not m:
            continue
        addr = 0
        for term in m.group(2).split('+'):
            term = term.strip()
            if '*' in term:
                reg, scale = term.split('*')
                addr += value(reg, r) * int(scale)
            elif term[0].isdigit():
                addr += int(term, 0)
            else:
                addr += value(term, r)
        src = m.group(3)
        v = int(src, 0) if src[0].isdigit() else value(src, r)
        width = {'byte': 0xff, 'word': 0xffff, 'dword': 0xffffffff, 'qword': (1 << 64) - 1}[m.group(1)]
        addr &= (1 << 64) - 1
        if abs(addr - r['RSP']) < STACK_WINDOW:
            continue
        out.append((off, addr, v & width, m.group(1)))
    return out


def main(argv):
    if len(argv) >= 4 and argv[0] == 'steps':
        lst = listing(argv[1])
        trace = checked(lst, steps(argv[2], int(argv[3], 16)), argv[2])
        start = int(argv[4], 16) if len(argv) > 4 else None
        on = start is None
        for off, r in trace:
            on = on or off == start
            if on:
                regs = ' '.join(f'{k}={r[k]:x}' for k in SHOWN if k in r)
                print(f'{off:04x} {lst.get(off, "?"):45s} {regs}')
        return
    if len(argv) == 7 and argv[0] == 'stores':
        la, lb = listing(argv[1]), listing(argv[4])
        a = stores(la, checked(la, steps(argv[2], int(argv[3], 16)), argv[2]))
        b = stores(lb, checked(lb, steps(argv[5], int(argv[6], 16)), argv[5]))
        print(f'stores: A {len(a)}, B {len(b)}')
        for i, (x, y) in enumerate(zip(a, b)):
            if x[1:] != y[1:]:
                print(f'first difference at store {i}')
                for k in range(max(0, i - 3), min(i + 4, len(a), len(b))):
                    print(k, 'A %04x %x %x %s' % a[k], '| B %04x %x %x %s' % b[k])
                return
        print('no difference in the common prefix')
        return
    sys.exit(__doc__)


if __name__ == '__main__':
    signal.signal(signal.SIGPIPE, signal.SIG_DFL)
    main(sys.argv[1:])
