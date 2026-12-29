//! Runs eBPF programs read from standard input, all integers little-endian:
//!
//! request: u32 program length, the program, u32 functions, per function
//! (u32 first instruction, u16 stack bytes), u32 memory length, the memory.
//! reply: u8 0 and the u64 result and the memory, or u8 1, u32 length and an
//! error message.
//!
//! The program is entered with r1 pointing at the memory. Each reply is
//! flushed before the next request is read. Copied from nyanheft's
//! internal/bpfrun/vm, with that flush added.

use std::any::Any;
use std::io::{Read, Write};

fn word(r: &mut impl Read) -> Option<u32> {
    let mut b = [0; 4];
    r.read_exact(&mut b).ok()?;
    Some(u32::from_le_bytes(b))
}

fn bytes(r: &mut impl Read, n: u32) -> Vec<u8> {
    let mut b = vec![0; n as usize];
    r.read_exact(&mut b).expect("short request");
    b
}

/// The stack a function uses, which a call moves the frame pointer down by.
fn stack(_: &[u8], pc: usize, data: &mut dyn Any) -> u16 {
    // rbpf hands over the box it was given, not what is in it.
    let list = data
        .downcast_ref::<Box<dyn Any>>()
        .and_then(|b| b.downcast_ref::<Vec<(u32, u16)>>())
        .expect("stack sizes");
    list.iter()
        .find(|f| f.0 as usize == pc)
        .map_or(512, |f| f.1)
}

fn run(prog: &[u8], functions: Vec<(u32, u16)>, memory: &mut [u8]) -> Result<u64, String> {
    let mut vm = rbpf::EbpfVmRaw::new(Some(prog)).map_err(|e| e.to_string())?;
    vm.set_stack_usage_calculator(stack, Box::new(functions))
        .map_err(|e| e.to_string())?;
    vm.execute_program(memory).map_err(|e| e.to_string())
}

fn main() {
    let mut input = std::io::BufReader::new(std::io::stdin().lock());
    let mut output = std::io::BufWriter::new(std::io::stdout().lock());
    while let Some(n) = word(&mut input) {
        let prog = bytes(&mut input, n);
        let count = word(&mut input).expect("short request");
        let functions = (0..count)
            .map(|_| {
                let pc = word(&mut input).expect("short request");
                let b = bytes(&mut input, 2);
                (pc, u16::from_le_bytes([b[0], b[1]]))
            })
            .collect();
        let n = word(&mut input).expect("short request");
        let mut memory = bytes(&mut input, n);
        match run(&prog, functions, &mut memory) {
            Ok(result) => {
                output.write_all(&[0]).unwrap();
                output.write_all(&result.to_le_bytes()).unwrap();
                output.write_all(&memory).unwrap();
            }
            Err(e) => {
                output.write_all(&[1]).unwrap();
                output.write_all(&(e.len() as u32).to_le_bytes()).unwrap();
                output.write_all(e.as_bytes()).unwrap();
            }
        }
        // One reply per request: the test reads each before the next.
        output.flush().unwrap();
    }
    output.flush().unwrap();
}
