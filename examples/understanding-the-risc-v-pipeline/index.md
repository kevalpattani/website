---
title: "Understanding the RISC-V Five-Stage Pipeline: Datapath, Forwarding, and Hazard Verification"
description: "A first-principles walkthrough of an in-order RV32I five-stage processor pipeline—covering throughput math, forwarding priority, load-use stalls, branch penalties, and synthesizable SystemVerilog RTL with assertions."
date: 2026-12-20
slug: understanding-the-risc-v-pipeline
tags:
  - computer-architecture
  - risc-v
  - systemverilog
  - rtl-design
draft: false
math: true
font: serif
---

> **Note:** This is a development sample article stored under `examples/` for testing long-form technical typography, RTL syntax highlighting, build-time KaTeX math rendering, SVG diagrams, and reading rhythm. It is automatically excluded from public production builds.

Building a single-cycle RV32I core is an illuminating exercise: you wire an instruction memory, a 32-entry register file, an ALU, a data memory, and a handful of multiplexers, and within a few hundred lines of SystemVerilog you can execute compiled C programs. Yet a single-cycle processor pays a severe physical penalty. Every instruction—whether a trivial `addi` or a full 32-bit `lw`—must wait for the worst-case combinational path across the entire machine before the next rising clock edge arrives.

Pipelining breaks that monolithic combinational path into shorter, roughly balanced stages separated by edge-triggered flip-flops. In exchange for a modest area cost in pipeline registers and control logic, an in-order scalar pipeline approaches a throughput of one instruction retired per clock cycle while running at several times the clock frequency of its single-cycle counterpart. The catch, of course, is that overlapping instructions in flight creates **hazards**: subtle temporal interactions across data dependencies, control-flow transfers, and shared hardware resources.

This note develops the microarchitecture of a classic five-stage RV32I pipeline from first principles. We derive the performance equations that justify each design trade-off, inspect the exact forwarding and stall conditions in synthesizable SystemVerilog, and finish with SystemVerilog Assertions (SVA) that catch the most common pipeline bugs before they ever reach an FPGA bitstream.

## Why Pipeline? Latency, Throughput, and CPI

Consider an unpipelined RV32I datapath whose critical combinational propagation delay is $t_{\text{comb}} = 10\text{ ns}$ (a $100\text{ MHz}$ ceiling). If we partition that datapath into $k = 5$ stages with individual combinational delays $t_1, t_2, \dots, t_k$, and insert pipeline registers with clock-to-Q plus setup overhead $t_{\text{reg}}$, then the minimum achievable clock period $t_{\text{clk}}$ is bounded by the slowest stage:

$$
t_{\text{clk}} \ge \max_{1 \le i \le k}(t_i) + t_{\text{reg}}
$$

Notice an often-overlooked consequence of this equation: pipelining does **not** reduce the latency of a single instruction—in fact, the total time from fetch to writeback increases from $t_{\text{comb}}$ to $k \cdot t_{\text{clk}}$ because of stage imbalance and register overhead $k \cdot t_{\text{reg}}$. What improves dramatically is **throughput**: once the pipeline is full, one instruction completes every $t_{\text{clk}}$ seconds in the ideal case.

For a sequence of $N$ instructions with no stalls, the execution time is $(N + k - 1)\,t_{\text{clk}}$. In steady state ($N \gg k$), the speedup relative to the single-cycle baseline is:

$$
S = \frac{t_{\text{single}}}{\text{CPI}_{\text{eff}} \cdot t_{\text{pipe}}} = \frac{t_{\text{single}}}{\left(1 + \text{CPI}_{\text{stall}}\right) t_{\text{pipe}}}
$$

Here $\text{CPI}_{\text{eff}}$ is the effective cycles per instruction, decomposed into the ideal scalar baseline of $1$ cycle per instruction plus the average stall cycles incurred per instruction across all hazard classes:

$$
\text{CPI}_{\text{eff}} = 1 + f_{\text{load-use}} \cdot P_{\text{lu}} + f_{\text{branch}} \cdot p_{\text{mispred}} \cdot P_{\text{br}} + \text{CPI}_{\text{mem}}
$$

where $f_{\text{load-use}}$ is the dynamic fraction of instructions causing an unbypassable load-use dependency (with penalty $P_{\text{lu}} = 1$ cycle), $f_{\text{branch}}$ is the dynamic branch frequency, $p_{\text{mispred}}$ is the branch misprediction rate, $P_{\text{br}}$ is the branch resolution penalty (typically $2$ cycles when branches resolve in `EX`), and $\text{CPI}_{\text{mem}}$ captures instruction/data cache misses[^cpi-baseline].

Even a small imbalance in those stall terms erodes clock-frequency gains rapidly. Suppose our five-stage pipeline cuts $t_{\text{clk}}$ from $10\text{ ns}$ to $2.4\text{ ns}$ (a $4.17\times$ clock boost). Without forwarding, frequent back-to-back ALU dependencies easily push $\text{CPI}_{\text{eff}}$ above $2.2$, throwing away more than half of the frequency speedup. With full EX/MEM and MEM/WB forwarding and a minimal 1-cycle load-use interlock, realistic integer workloads often achieve $\text{CPI}_{\text{eff}} \approx 1.15\text{–}1.25$, delivering more than $3.3\times$ net speedup over the single-cycle core.

## Anatomy of the Five-Stage RV32I Datapath

The textbook five-stage decomposition—**IF** (Instruction Fetch), **ID** (Instruction Decode & Register Read), **EX** (Execute & Branch Resolution), **MEM** (Data Memory Access), and **WB** (Register Writeback)—maps naturally onto the regular fixed-width 32-bit encoding of RV32I. Because `rs1` (bits `[19:15]`), `rs2` (bits `[24:20]`), and `rd` (bits `[11:7]`) occupy fixed positions across every RV32I instruction format, the register file read ports can be indexed in parallel with opcode decoding in `ID`.

![Five-stage RV32I pipeline diagram with forwarding and hazard control](images/pipeline-stages.svg "Figure 1: Five-stage RV32I pipeline datapath showing inter-stage registers (IF/ID, ID/EX, EX/MEM, MEM/WB), EX/MEM and MEM/WB operand forwarding loops, and the load-use stall / branch flush control paths.")

Each inter-stage register captures both **data** (operands, immediates, PC values, ALU results) and **control signals** (ALU operation, memory read/write enables, writeback source select, `reg_write` enable) generated during `ID`. Carrying control signals forward alongside the instruction they govern—rather than re-decoding the opcode in every downstream stage—keeps stage logic local, simplifies formal invariants, and ensures that flushing an instruction is as simple as zeroing its `valid` bit and side-effect enables (`reg_write`, `mem_write`, `mem_read`).

### Stage-by-Stage Responsibilities

1. **IF (Instruction Fetch):** Drives the current program counter `pc_if` into the instruction memory or I-cache and computes the sequential next PC `pc_if + 4`. A multiplexer selects between `pc_if + 4` and a redirected target (`branch_target_ex` or trap vector `mtvec`). When `stall_if` is asserted, both the PC register and the `IF/ID` pipeline register hold their current state.
2. **ID (Instruction Decode & Register Read):** Decodes the 32-bit instruction word into structured control signals, sign-extends the appropriate immediate format (`I`, `S`, `B`, `U`, or `J`), and reads source operands `rs1` and `rs2` from the 32×32-bit architectural register file (where register `x0` is hardwired to zero).
3. **EX (Execute & Branch Compare):** Selects the most up-to-date values for `rs1` and `rs2` via the forwarding multiplexers, executes the ALU operation (arithmetic, logic, shifts, comparisons, or effective address calculation `rs1 + imm` for loads/stores), and resolves conditional branch outcomes (`beq`, `bne`, `blt`, `bge`, `bltu`, `bgeu`) as well as jump targets (`jal`, `jalr`).
4. **MEM (Data Memory Access):** Issues aligned byte, halfword, or word loads and stores to data memory (or D-cache). Non-memory instructions simply pass their ALU result and destination register index `rd` through `MEM` untouched.
5. **WB (Writeback):** Selects between the ALU result, the sign- or zero-extended load data, or `pc + 4` (for `jal`/`jalr`), and commits the result back into `RF[rd]` on the rising clock edge whenever `reg_write && (rd != 5'd0)`.

> Note that RISC-V specifies a flat 2^32^-byte virtual/physical address space for RV32I. Keeping the register file writeback gated by `rd != 5'd0`—and additionally checking `rd != 5'd0` in the forwarding comparators—prevents subtle bugs where an instruction like `addi x0, x1, 5` appears to produce a forwardable result.

### Pipeline Register Representation in SystemVerilog

Packing inter-stage state into strongly typed `struct packed` definitions eliminates dozens of error-prone individual port connections and makes waveform inspection in GTKWave or Verilator far cleaner. Below is a representative `ex_mem_t` pipeline register with synchronous reset, stall, and flush controls:

```systemverilog
typedef struct packed {
  logic        valid;
  logic [31:0] pc;
  logic [31:0] alu_result;
  logic [31:0] store_data;
  logic [4:0]  rd;
  logic [2:0]  funct3;
  logic        mem_read;
  logic        mem_write;
  logic        reg_write;
  logic [1:0]  wb_sel;      // 2'b00: ALU, 2'b01: MEM, 2'b10: PC+4
} ex_mem_t;

module pipe_reg_ex_mem (
  input  logic    clk,
  input  logic    rst_n,
  input  logic    stall_i,
  input  logic    flush_i,
  input  ex_mem_t d_i,
  output ex_mem_t q_o
);
  always_ff @(posedge clk or negedge rst_n) begin
    if (!rst_n) begin
      q_o <= '0;
    end else if (flush_i) begin
      // Clearing valid and write enables injects a clean architectural NOP bubble.
      q_o           <= '0;
      q_o.valid     <= 1'b0;
      q_o.mem_read  <= 1'b0;
      q_o.mem_write <= 1'b0;
      q_o.reg_write <= 1'b0;
    end else if (!stall_i) begin
      q_o <= d_i;
    end
  end
endmodule
```

Notice the ordering of `flush_i` vs. `stall_i`: in a pipeline where a downstream memory stall can coincide with a branch redirect, you must be deliberate about priority. Typically, a memory backpressure stall (`dmem_stall`) freezes the entire pipeline so no in-flight memory transaction is dropped, while a local load-use stall freezes `IF` and `ID` and flushes `ID/EX` (injecting a bubble between the load and its dependent consumer).

## Data Hazards and Operand Forwarding

In an in-order five-stage pipeline where all register reads happen in `ID` and all register writes happen in `WB`, only **Read-After-Write (RAW)** data hazards can occur[^war-waw]. Write-After-Read (WAR) and Write-After-Write (WAW) hazards cannot arise because instructions never overtake one another and every write commits strictly in program order at the final stage.

Consider the following short RV32I loop kernel that accumulates elements from an array in memory:

```riscv
# Sum N 32-bit integers: a0 = base pointer, a1 = count, a2 = accumulator
.text
.globl array_sum
array_sum:
    mv   a2, zero          # a2 = 0 (accumulator)
    beqz a1, done          # control hazard if taken
loop:
    lw   t0, 0(a0)         # loads word into t0 (available after MEM)
    add  a2, a2, t0        # RAW load-use hazard on t0 -> 1-cycle stall + MEM/WB fwd!
    addi a0, a0, 4         # independent of t0, depends on prior a0
    addi a1, a1, -1        # decrements loop counter a1
    bnez a1, loop          # RAW EX-to-EX hazard on a1 + control hazard
done:
    mv   a0, a2            # return sum in a0
    ret
```

Trace the dependencies inside `loop`:

1. `lw t0, 0(a0)` produces `t0` at the **end of `MEM`**, whereas `add a2, a2, t0` immediately needs `t0` at the **beginning of `EX`**. No wire can send data backward in time! We must stall `add` in `ID` for one clock cycle, insert a NOP bubble into `ID/EX`, and then forward `t0` from `MEM/WB` into `EX` on the following cycle.
2. On the next iteration, `add a2, a2, t0` writes `a2` in `EX`, and the next instruction's dependency—or `addi a1, a1, -1` feeding `bnez a1, loop`—needs the ALU result on the very next cycle. Because `EX` has already computed the new `a1` by the end of `EX`, we can forward it directly from the `EX/MEM` pipeline register back to the `EX` input multiplexer with **zero stall cycles**.

### Forwarding Priority Rules

What if **both** the instruction in `EX/MEM` and the instruction in `MEM/WB` write to the same register `rd` that the instruction in `ID/EX` is reading? For instance:

```riscv
addi x5, x1, 1    # now in MEM/WB (older)
addi x5, x5, 2    # now in EX/MEM (newer)
add  x6, x5, x2   # now in ID/EX  (consumer)
```

The consumer in `ID/EX` must receive the **most recent** architectural value—the one in `EX/MEM`, not the stale value in `MEM/WB`. Therefore, the `EX/MEM` match **strictly takes priority** over the `MEM/WB` match.

| Producer Stage | Condition | `fwd_sel` | Source Selected in `EX` | Stall Required? |
| :--- | :--- | :---: | :--- | :---: |
| None | No matching active writer or `rs == x0` | `2'b00` | Register file value from `ID/EX` | No |
| `EX/MEM` (ALU) | `ex_mem.reg_write && ex_mem.rd != 0 && ex_mem.rd == id_ex.rs` | `2'b10` | `ex_mem.alu_result` | No |
| `MEM/WB` | `mem_wb.reg_write && mem_wb.rd != 0 && mem_wb.rd == id_ex.rs` (and no `EX/MEM` match) | `2'b01` | `wb_data` (ALU or Load result) | No |
| `ID/EX` (Load) | `id_ex.mem_read && id_ex.rd != 0 && (id_ex.rd == if_id.rs1 \|\| id_ex.rd == if_id.rs2)` | — | Stall 1 cycle, then forward via `MEM/WB` | **Yes (1 cycle)** |
| `WB` vs. `ID` | Simultaneous write in `WB` and read in `ID` of same register | — | Internal register-file write-first bypass | No |

That final row is a classic subtle trap! When instruction $i$ is in `WB` and instruction $i+3$ is in `ID`, they access the register file in the same clock cycle. If the register file is implemented as synchronous flip-flops that update only on the rising clock edge, `ID` would read the **old** value unless either (a) the register file writes on the falling edge (double-pumping, discouraged on FPGAs because it cuts setup margin in half), or (b) the register file includes a tiny combinational **write-first bypass**:

```systemverilog
assign rs1_data_o = (rs1_addr_i == 5'd0)                                ? 32'd0 :
                    (we_i && (rd_addr_i == rs1_addr_i))                 ? wd_i  :
                                                                          regs[rs1_addr_i];
```

The write-first bypass costs only a single 32-bit 2:1 mux per read port and keeps the entire processor strictly single-edge synchronous.

### Synthesizable Parameterized Forwarding Unit and Bypass Mux Array

Rather than duplicating identical comparison and multiplexing logic for `rs1` and `rs2`, we can parameterize the forwarding unit by the number of source operand ports (`NUM_PORTS = 2`) and instantiate the bypass multiplexers with a `generate` block:

```systemverilog
package rv32_fwd_pkg;
  typedef enum logic [1:0] {
    FWD_NONE   = 2'b00,
    FWD_MEM_WB = 2'b01,
    FWD_EX_MEM = 2'b10
  } fwd_sel_e;
endpackage

module rv32_forwarding_unit #(
  parameter int unsigned NUM_PORTS = 2,
  parameter int unsigned XLEN      = 32
) (
  input  logic [4:0]                 id_ex_rs_i       [NUM_PORTS],
  input  logic [XLEN-1:0]            id_ex_rdata_i    [NUM_PORTS],

  input  logic                       ex_mem_reg_wr_i,
  input  logic [4:0]                 ex_mem_rd_i,
  input  logic [XLEN-1:0]            ex_mem_alu_res_i,

  input  logic                       mem_wb_reg_wr_i,
  input  logic [4:0]                 mem_wb_rd_i,
  input  logic [XLEN-1:0]            mem_wb_data_i,

  output rv32_fwd_pkg::fwd_sel_e     fwd_sel_o        [NUM_PORTS],
  output logic [XLEN-1:0]            fwd_operand_o    [NUM_PORTS]
);
  import rv32_fwd_pkg::*;

  genvar p;
  generate
    for (p = 0; p < NUM_PORTS; p++) begin : gen_fwd_port
      logic match_ex_mem;
      logic match_mem_wb;

      always_comb begin
        match_ex_mem = ex_mem_reg_wr_i
                    && (ex_mem_rd_i != 5'd0)
                    && (ex_mem_rd_i == id_ex_rs_i[p]);

        match_mem_wb = mem_wb_reg_wr_i
                    && (mem_wb_rd_i != 5'd0)
                    && (mem_wb_rd_i == id_ex_rs_i[p]);

        // EX/MEM strictly dominates MEM/WB because EX/MEM holds the younger writer.
        if (match_ex_mem) begin
          fwd_sel_o[p]     = FWD_EX_MEM;
          fwd_operand_o[p] = ex_mem_alu_res_i;
        end else if (match_mem_wb) begin
          fwd_sel_o[p]     = FWD_MEM_WB;
          fwd_operand_o[p] = mem_wb_data_i;
        end else begin
          fwd_sel_o[p]     = FWD_NONE;
          fwd_operand_o[p] = id_ex_rdata_i[p];
        end
      end
    end
  endgenerate
endmodule
```

#### Store-Data Bypass Subtlety

One important edge case hides in **store instructions** (`sw rs2, offset(rs1)`). A store reads `rs1` for the base address and `rs2` for the value to write to memory. Both `rs1` and `rs2` need forwarding in `EX`! However, `rs2` must be forwarded into the `store_data` field of `EX/MEM` *before* the ALU's second-operand mux selects the sign-extended S-type immediate. Forgetting to tap `fwd_operand_o[1]` for `store_data` is one of the most frequent bugs in first-time RISC-V implementations, and tapping the post-ALU mux instead also needlessly degrades the flip-flop setup margin (t~su~) on the store data path.

## Load-Use Interlocks and Control Hazards

### Detecting Load-Use Hazards in `ID`

When a load instruction (`lw`, `lh`, `lb`, `lhu`, `lbu`) resides in `ID/EX`, its data will not return from data memory until the end of the next cycle (`MEM`). If the instruction currently decoding in `IF/ID` actually consumes that destination register, we must stall `IF` and `ID` for one cycle and flush `ID/EX` into a bubble.

Notice the word **actually**: not every RV32I instruction uses `rs1` or `rs2`. For example, `lui rd, imm` or `jal rd, offset` contains arbitrary immediate bits in bitfields `[19:15]` and `[24:20]`. Checking `if_id_uses_rs1_i` and `if_id_uses_rs2_i` avoids spurious false stalls whenever an immediate bit pattern happens to equal `id_ex_rd_i`[^false-stall].

```systemverilog
module rv32_hazard_unit (
  input  logic       id_ex_valid_i,
  input  logic       id_ex_mem_read_i,
  input  logic [4:0] id_ex_rd_i,

  input  logic       if_id_valid_i,
  input  logic       if_id_uses_rs1_i,
  input  logic [4:0] if_id_rs1_i,
  input  logic       if_id_uses_rs2_i,
  input  logic [4:0] if_id_rs2_i,

  input  logic       branch_taken_ex_i,
  input  logic       dmem_stall_i,

  output logic       stall_if_o,
  output logic       stall_id_o,
  output logic       flush_id_o,
  output logic       flush_ex_o
);
  logic load_use_hazard;

  always_comb begin
    load_use_hazard = id_ex_valid_i && id_ex_mem_read_i && (id_ex_rd_i != 5'd0)
                   && if_id_valid_i
                   && ((if_id_uses_rs1_i && (id_ex_rd_i == if_id_rs1_i)) ||
                       (if_id_uses_rs2_i && (id_ex_rd_i == if_id_rs2_i)));

    // External memory backpressure freezes the front end; otherwise stall on load-use.
    stall_if_o = dmem_stall_i || (load_use_hazard && !branch_taken_ex_i);
    stall_id_o = dmem_stall_i || (load_use_hazard && !branch_taken_ex_i);

    // A taken branch in EX invalidates the two speculatively fetched instructions in IF and ID.
    flush_id_o = !dmem_stall_i && branch_taken_ex_i;
    flush_ex_o = !dmem_stall_i && (branch_taken_ex_i || load_use_hazard);
  end
endmodule
```

Look closely at the interaction between `branch_taken_ex_i` and `load_use_hazard`: if the instruction in `EX` is a **taken branch** (Wait: can a taken branch also be `id_ex_mem_read_i`? No, branches never assert `mem_read`, so they are mutually exclusive!). Even so, gating `stall_if_o` with `!branch_taken_ex_i` documents the architectural priority clearly: a redirect from an older instruction in `EX` always overrides any local hazard involving younger speculative instructions in `IF` or `ID`.

### Control Hazards and Branch Resolution Timing

Conditional branches in RV32I (`beq`, `bne`, `blt`, `bge`, `bltu`, `bgeu`) compare two registers directly—there are no architectural condition codes or status flags to forward. That leaves two microarchitectural choices for branch resolution:

1. **Resolve branches in `EX` (2-cycle penalty):** Reuses the main ALU/comparator after the forwarding multiplexers. Keeps the `ID` stage short and avoids adding an extra forwarding path into `ID`, at the cost of flushing two speculatively fetched instructions (`IF` and `ID`) whenever a branch is mispredicted.
2. **Resolve branches in `ID` (1-cycle penalty):** Adds a dedicated equality/magnitude comparator in `ID` plus an extra forwarding path from `EX/MEM` into `ID`, and forces a 1-cycle stall whenever an ALU instruction immediately precedes a dependent branch (`addi a1, a1, -1; bnez a1, loop`).

Let's quantify the trade-off! Suppose branches account for $f_{\text{branch}} = 0.18$ of dynamic instructions, and a static "predict-not-taken" policy mispredicts $p_{\text{mispred}} = 0.60$ of them (since backward loop branches are usually taken). With EX-stage resolution ($P_{\text{br}} = 2$), the branch stall contribution is:

$$
\text{CPI}_{\text{branch}} = 0.18 \times 0.60 \times 2 = 0.216 \text{ cycles/instruction}
$$

Adding even a tiny 64-entry 2-bit saturating Branch History Table (BHT) and a Branch Target Buffer (BTB) in `IF` typically cuts $p_{\text{mispred}}$ from $60\%$ down below $12\%$, shrinking $\text{CPI}_{\text{branch}}$ from $0.216$ to $0.043$—without lengthening the `ID` critical timing path at all. On FPGAs, keeping `ID` clean and investing a small LUTRAM block in a BHT/BTB almost always beats moving branch comparison into `ID`.

## Verifying Pipeline Correctness with SVA Assertions

Directed assembly tests catch obvious mistakes, but pipeline bugs love rare corner cases: a load-use stall occurring on the exact cycle a branch resolves, a store writing `x0` while a younger instruction reads `x0`, or a forwarding path accidentally selecting `MEM/WB` when `EX/MEM` also matches. Embedding lightweight SystemVerilog Assertions (SVA) directly alongside the RTL lets both simulation (Verilator, Questa, VCS) and formal tools (SymbiYosys) continuously enforce microarchitectural invariants:

```systemverilog
`ifdef FORMAL
  // 1. Register x0 must never be forwarded from any downstream stage.
  assert property (@(posedge clk) disable iff (!rst_n)
    (id_ex_rs_i[0] == 5'd0) |-> (fwd_sel_o[0] == rv32_fwd_pkg::FWD_NONE));

  assert property (@(posedge clk) disable iff (!rst_n)
    (id_ex_rs_i[1] == 5'd0) |-> (fwd_sel_o[1] == rv32_fwd_pkg::FWD_NONE));

  // 2. Forwarding select must always be a valid one-of-three encoding (never 2'b11).
  assert property (@(posedge clk) disable iff (!rst_n)
    (fwd_sel_o[0] != 2'b11) && (fwd_sel_o[1] != 2'b11));

  // 3. A flushed EX stage must never commit an architectural register or memory write.
  assert property (@(posedge clk) disable iff (!rst_n)
    flush_ex_o |=> (!ex_mem_q.valid && !ex_mem_q.reg_write && !ex_mem_q.mem_write));

  // 4. Load-use stall must hold PC constant on the following cycle (unless external reset).
  assert property (@(posedge clk) disable iff (!rst_n)
    (stall_if_o && !flush_id_o) |=> $stable(pc_if));
`endif
```

<details>
<summary>Deep Dive: Why RISC-V Formal (RVFI) Complements Local Assertions</summary>

Local assertions verify *internal* microarchitectural invariants (such as forwarding exclusivity and bubble cleanliness), but they do not by themselves prove that the entire pipeline implements the RV32I ISA specification. Connecting the retirement (`WB`) stage to the **RISC-V Formal Interface (RVFI)**—which exposes `rvfi_valid`, `rvfi_order`, `rvfi_insn`, `rvfi_rs1_rdata`, `rvfi_rs2_rdata`, `rvfi_rd_wdata`, `rvfi_pc_rdata`, and `rvfi_pc_wdata`—allows a bounded model checker like `sby` (SymbiYosys) to prove mathematically across every possible instruction sequence up to depth $k$ that no combination of forwarding, stalls, and flushes can ever diverge from the golden sequential reference model.

In practice, running a 16-cycle bounded formal proof with `riscv-formal` takes under two minutes on a laptop and routinely uncovers subtle forwarding/flush interactions that millions of random simulation cycles miss.

</details>

## Closing Thoughts and Practical Guidelines

Designing a clean five-stage RISC-V pipeline is ultimately an exercise in **clarity of ownership**. Every cycle, every instruction belongs to exactly one stage; every state update is guarded by a single `valid` bit; and every hazard is resolved by a small, total priority function:

- **Keep `x0` invariant everywhere:** Gate both register-file writes and forwarding match comparators with `rd != 5'd0`.
- **Use write-first register-file bypassing:** Avoid falling-edge register writes so static timing analysis stays clean with a single clock domain and full-cycle $t_{\text{clk}}$ budgets.
- **Explicitly track operand usage:** Decode `uses_rs1` and `uses_rs2` in `ID` to eliminate phantom load-use stalls on U-type and J-type immediates.
- **Verify invariants early:** Pair unit tests with SVA properties and `riscv-formal` before optimizing clock frequency or adding caches.

Once these foundations are solid, extending the core with a branch target buffer, compressed instructions (`RVC`), M-extension multi-cycle multiply/divide, or Wishbone/AXI4-Lite bus interfaces becomes an incremental, verifiable progression rather than a debugging marathon.

[^cpi-baseline]: In an ideal single-issue scalar processor, at most one instruction enters `IF` and at most one retires from `WB` per clock cycle, establishing $\text{CPI}_{\text{ideal}} = 1$. Superscalar designs reduce ideal CPI below $1$ by fetching and issuing $W > 1$ instructions per cycle, at a substantial cost in bypass network complexity ($O(W^2)$ comparators).
[^war-waw]: This holds as long as all instructions complete in order at `WB`. Once you introduce variable-latency execution units (such as an iterative divider or floating-point unit) that can write back out of order, WAW hazards reappear and require scoreboarding or register renaming.
[^false-stall]: Specifically, `U`-type (`lui`, `auipc`) and `J`-type (`jal`) instructions read neither `rs1` nor `rs2`; `I`-type ALU instructions, loads, and `jalr` read only `rs1`; and `R`-type, `S`-type (stores), and `B`-type (branches) read both `rs1` and `rs2`.
