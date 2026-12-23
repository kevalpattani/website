---
title: "A Practical Introduction to FPGA Timing Closure"
description: "Reading static timing reports, deriving setup and hold slack from first principles, writing clean SDC constraints, and breaking combinational critical paths with targeted RTL pipelining."
date: 2026-11-14
slug: practical-introduction-to-fpga-timing-closure
tags:
  - fpga
  - eda
  - timing-closure
  - systemverilog
draft: false
math: true
font: sans
---

> **Note:** This is a development sample article stored under `examples/` demonstrating the sans-serif (`font: sans`) reading mode, timing equations, SDC/SystemVerilog syntax highlighting, and SVG waveform diagrams. It is excluded from public production builds.

Every FPGA designer eventually encounters the same humbling moment: your RTL passes every directed and randomized testbench in Verilator or cocotb, synthesizes cleanly without warnings, and then place-and-route finishes with a single glaring number in red—**WNS = -1.42 ns**. When a design fails static timing analysis (STA), functional simulation tells you nothing because behavioral simulators assume zero gate and wire delay. On real silicon, however, a negative setup slack means the capture flip-flop may sample an unstable transition, corrupting state or entering metastability.

Timing closure is the iterative engineering discipline of ensuring that every synchronous path meets its setup and hold requirements across worst-case process, voltage, and temperature (PVT) corners. Rather than blindly cranking up synthesis effort flags, closing timing reliably begins with understanding the two inequalities that govern every synchronous digital circuit.

## Setup and Hold Constraints from First Principles

Consider two rising-edge-triggered flip-flops (`FF1` launching data, `FF2` capturing data) connected by a cloud of LUTs, carry chains, and programmable interconnect routing on an FPGA fabric.

![Register-to-register setup and hold timing diagram](images/setup-hold-window.svg "Figure 1: Synchronous register-to-register timing relationship showing launch clock, skewed capture clock, clock-to-Q delay, combinational propagation delay, and positive setup slack.")

### The Setup Inequality (Maximum Delay Path)

Data launched by `FF1` on clock edge $t = 0$ must propagate through the flip-flop's clock-to-Q delay ($t_{\text{cq}}$) and the maximum combinational logic and routing delay ($t_{\text{comb,max}}$) before the next capture clock edge arrives at `FF2` minus its setup requirement ($t_{\text{su}}$) and clock uncertainty ($t_{\text{uncert}}$, capturing PLL jitter):

$$
t_{\text{arrival,max}} = t_{\text{cq,max}} + t_{\text{comb,max}}
$$

$$
t_{\text{required,setup}} = T_{\text{clk}} + t_{\text{skew}} - t_{\text{su}} - t_{\text{uncert}}
$$

where $t_{\text{skew}} = t_{\text{clk,capture}} - t_{\text{clk,launch}}$ is the clock skew between the destination and source registers. The **setup slack** is simply the required time minus the arrival time:

$$
S_{\text{setup}} = t_{\text{required,setup}} - t_{\text{arrival,max}} = T_{\text{clk}} + t_{\text{skew}} - t_{\text{cq,max}} - t_{\text{comb,max}} - t_{\text{su}} - t_{\text{uncert}} \ge 0
$$

Whenever $S_{\text{setup}} < 0$, the path is too slow for the target clock period $T_{\text{clk}}$. Notice that **increasing $T_{\text{clk}}$** (lowering $f_{\text{clk}}$) always improves setup slack, while shortening $t_{\text{comb,max}}$ by reducing LUT levels or shortening long routing hops fixes the root cause at full speed.

### The Hold Inequality (Minimum Delay Path)

Hold checks verify the opposite failure mode: on the **same** clock edge, newly launched data from `FF1` must not race through a short combinational path so quickly that it overwrites the *previous* cycle's value at `FF2` before `FF2`'s hold window ($t_h$) has elapsed:

$$
S_{\text{hold}} = \left(t_{\text{cq,min}} + t_{\text{comb,min}}\right) - \left(t_{\text{skew}} + t_h + t_{\text{uncert}}\right) \ge 0
$$

Crucially, $T_{\text{clk}}$ **does not appear** in the hold equation! Slowing down the clock will never fix a hold violation[^hold-clock]. On modern FPGAs with dedicated low-skew global clock trees (`BUFG` / global routing networks), intra-domain hold violations are rare and are usually fixed automatically by the router inserting tiny routing detours—unless you accidentally introduce gated clocks in fabric LUTs, which injects massive uncontrolled $t_{\text{skew}}$!

## Writing Clean Timing Constraints (SDC / XDC)

Static timing tools cannot optimize what you have not constrained. At minimum, every synchronous FPGA design needs explicit clock definitions, clock uncertainty margins, and boundary constraints for external I/O pins[^sdc-dialect]. A clean starting point in Synopsys Design Constraints (SDC) looks like this:

```sdc
# Primary 200 MHz system clock (T_clk = 5.000 ns)
create_clock -name sys_clk -period 5.000 [get_ports clk_i]

# Account for board oscillator and MMCM/PLL jitter
set_clock_uncertainty -setup 0.120 [get_clocks sys_clk]
set_clock_uncertainty -hold  0.050 [get_clocks sys_clk]

# Constrain synchronous external inputs/outputs relative to sys_clk
set_input_delay  -clock sys_clk -max 1.400 [get_ports {rx_valid_i rx_data_i[*]}]
set_input_delay  -clock sys_clk -min 0.300 [get_ports {rx_valid_i rx_data_i[*]}]
set_output_delay -clock sys_clk -max 1.200 [get_ports {tx_valid_o tx_data_o[*]}]
set_output_delay -clock sys_clk -min -0.100 [get_ports {tx_valid_o tx_data_o[*]}]

# Asynchronous clock domain crossing: constrain datapath delay, never blanket false-path a Gray FIFO!
set_max_delay -datapath_only -from [get_clocks sys_clk] -to [get_clocks eth_clk] 4.500
```

Resist the temptation to silence failing paths with `set_false_path`. A false path tells the router that **infinite delay is acceptable**—which can leave a multi-bit Gray-coded pointer with $20\text{ ns}$ of inter-bit skew across a clock domain crossing, breaking CDC correctness completely. Use `set_max_delay -datapath_only` bounded by the faster clock period instead.

## Diagnosing a Real Critical Path Report

Suppose our $200\text{ MHz}$ ($T_{\text{clk}} = 5.00\text{ ns}$) packet parser reports Worst Negative Slack (WNS) of $-0.84\text{ ns}$. Inspecting the top failing path breakdown immediately reveals where time is being spent:

| Path Element | Resource Type | Fanout | Logic Delay (ns) | Net Delay (ns) | Cumulative (ns) |
| :--- | :--- | :---: | :---: | :---: | :---: |
| `hdr_reg_q[31:0]` | `FDRE` (Launch FF) | 18 | 0.41 | 0.62 | 1.03 |
| `u_crc/lut_s1` | `LUT6` | 9 | 0.15 | 0.58 | 1.76 |
| `u_crc/lut_s2` | `LUT6` | 14 | 0.15 | 0.71 | 2.62 |
| `u_hash/mul_tree` | `CARRY4` × 4 | 6 | 0.54 | 0.68 | 3.84 |
| `u_lut_mux/sel_o` | `LUT6` + `MUXF7` | 32 | 0.28 | 0.94 | 5.06 |
| `u_cam/hit_d` | `LUT6` (Capture input) | 1 | 0.15 | 0.48 | 5.69 |
| **Total Arrival** | **6 logic levels** | — | **1.68** | **4.01** | **5.69** |

Look at the ratio between logic delay ($1.68\text{ ns}$, $29.5\%$) and net routing delay ($4.01\text{ ns}$, $70.5\%$). This is textbook FPGA behavior: **interconnect dominates logic**. Notice two red flags right away:

1. **Six combinational levels** between `hdr_reg_q` and `u_cam/hit_d` in a $5.0\text{ ns}$ clock period leaves zero room for routing congestion. At $200\text{ MHz}$ on a mid-range 7-series or Lattice ECP5 fabric, budget roughly $3\text{–}4$ LUT levels per pipeline stage.
2. **High fanout (`32`) on `u_lut_mux/sel_o`** forces the router to branch across multiple logic tiles, contributing nearly a full nanosecond ($0.94\text{ ns}$) on a single net.

## Fixing the Root Cause: Targeted RTL Pipelining

Rather than fighting the router with physical placement constraints (`PBLOCK`), the cleanest fix is to split the combinational cascade at its natural dataflow boundary—inserting a single pipeline register stage between the hash/CRC calculation and the lookup multiplexer. Because we also pass `valid` alongside the data, downstream logic simply observes one additional cycle of latency with unchanged throughput of one packet per cycle:

```systemverilog:linenos
module packet_classifier_pipe #(
  parameter int unsigned DATA_W = 32,
  parameter int unsigned HASH_W = 12
) (
  input  logic              clk,
  input  logic              rst_n,
  input  logic              in_valid_i,
  input  logic [DATA_W-1:0] hdr_word_i,
  output logic              out_valid_o,
  output logic [HASH_W-1:0] bucket_idx_o
);
  // Stage 1: CRC mixing + carry-chain fold (~2.6 ns, 3 logic levels)
  logic              s1_valid_q;
  logic [DATA_W-1:0] s1_mixed_q;
  logic [DATA_W-1:0] mixed_comb;

  always_comb begin
    mixed_comb = (hdr_word_i ^ {hdr_word_i[15:0], hdr_word_i[31:16]}) * 32'h0000_9E37;
  end

  always_ff @(posedge clk or negedge rst_n) begin
    if (!rst_n) begin
      s1_valid_q <= 1'b0;
      s1_mixed_q <= '0;
    end else begin
      s1_valid_q <= in_valid_i;
      s1_mixed_q <= mixed_comb;
    end
  end

  // Stage 2: Final hash fold + bucket selection (~2.1 ns, 2 logic levels)
  always_ff @(posedge clk or negedge rst_n) begin
    if (!rst_n) begin
      out_valid_o  <= 1'b0;
      bucket_idx_o <= '0;
    end else begin
      out_valid_o  <= s1_valid_q;
      bucket_idx_o <= s1_mixed_q[HASH_W-1:0] ^ s1_mixed_q[2*HASH_W-1:HASH_W];
    end
  end
endmodule
```

With that single register cut, our $5.69\text{ ns}$ path splits into two balanced paths of roughly $2.6\text{ ns}$ and $2.1\text{ ns}$, flipping our worst setup slack from $-0.84\text{ ns}$ to over $+2.1\text{ ns}$ of comfortable margin—even before enabling DSP48 inference on the constant multiply or register retiming.

## A Practical Timing Closure Checklist

When approaching a timing failure on a new FPGA build, work through this sequence in order before touching tool directives:

1. **Audit your constraints first.** Verify that every clock has an accurate period, no unintended combinational clocks exist, and asynchronous crossings use `set_max_delay -datapath_only` rather than unguarded false paths.
2. **Inspect the top 10 failing paths, not just WNS.** Check whether Total Negative Slack (TNS) comes from one deep arithmetic path or a single high-fanout reset/control net fanning out to thousands of registers.
3. **Avoid unnecessary resets on datapath registers.** On Xilinx/AMD and Intel/Altera FPGAs, high-fanout synchronous resets compete for dedicated control-set resources and block SRL/DSP register packing; reset only the `valid` / FSM control bits.
4. **Pipeline at the RTL level.** Adding one register stage to break a 6-LUT path into two 3-LUT paths is deterministic, portable across toolchains (Vivado, Quartus, Yosys/nextpnr), and far more maintainable than hand-placing slices.

[^hold-clock]: Because hold violations are independent of $T_{\text{clk}}$, a chip with a hold failure is dead on arrival at *any* clock frequency—even $1\text{ Hz}$—whereas a setup failure can at least be brought up at a reduced clock rate during silicon bring-up.
[^sdc-dialect]: Open-source flows such as Yosys + `nextpnr` support a practical subset of SDC/PCF timing constraints, while vendor suites like AMD Vivado use XDC (an SDC-based Tcl dialect) with identical `create_clock`, `set_input_delay`, and `set_max_delay` semantics.
