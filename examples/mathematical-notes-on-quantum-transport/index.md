---
title: "Mathematical Notes on Quantum Transport: From Landauer to NEGF"
description: "Compact mathematical notes covering coherent ballistic conductance, retarded Green's functions, contact self-energies, the Caroli transmission formula, and a minimal Python solver."
date: 2026-10-05
slug: mathematical-notes-on-quantum-transport
tags:
  - mathematics
  - quantum-transport
  - physics
  - python
draft: false
math: true
font: serif
---

> **Note:** This is a development sample article stored under `examples/` designed to exercise build-time KaTeX math rendering across inline formulas, matrices, integrals, summations, partial derivatives, piecewise functions, aligned derivations, and Python code blocks. It is excluded from public production builds.

As transistor gate lengths shrink into the single-digit nanometer regime, electrons traverse the channel faster than inelastic scattering events can randomize their phase. Classical drift–diffusion transport breaks down: instead of behaving like billiard balls bouncing through a resistor, carriers behave as coherent probability waves described by the Schrödinger equation coupled to open reservoirs.

The **Landauer–Büttiker** picture and the **Non-Equilibrium Green's Function (NEGF)** formalism give us a remarkably compact linear-algebraic framework for computing current through any nanoscopic device—whether a silicon nanowire, a molecular junction, or a tight-binding chain. Even better, the discrete tight-binding formulation connects directly to matrix algebra and hardware-friendly iterative linear solvers, where a batched pipeline of $B$ energy points with stage latency $L$ and initiation interval $I$ takes total cycles $C_B = L + (B-1)I$ to evaluate a full transmission spectrum!

## Coherent Transport and the Landauer Formula

Consider a phase-coherent conductor connected to a left reservoir at electrochemical potential $\mu_L$ and a right reservoir at $\mu_R$, with equilibrium Fermi–Dirac occupation functions:

$$
f_\alpha(E) = \frac{1}{1 + \exp\!\left(\dfrac{E - \mu_\alpha}{k_B T}\right)}, \qquad \alpha \in \{L, R\}
$$

where $k_B$ is Boltzmann's constant and $T$ is the lattice temperature. In the coherent limit (no phase-breaking scattering inside the device), the net steady-state electrical current $I$ flowing from left to right is governed by the **Landauer formula**:

$$
I = \frac{2e}{h} \int_{-\infty}^{+\infty} T(E)\,\bigl[f_L(E) - f_R(E)\bigr]\,dE
$$

Here $e$ is the elementary charge, $h = 2\pi\hbar$ is Planck's constant, the factor of $2$ accounts for spin degeneracy, and $T(E) \ge 0$ is the dimensionless transmission probability at energy $E$. Taking the low-bias linear-response limit ($\mu_L - \mu_R = eV \to 0$) via a first-order Taylor expansion of the Fermi function yields the zero-bias conductance $G$:

$$
G = \left.\frac{\partial I}{\partial V}\right|_{V=0} = \frac{2e^2}{h} \int_{-\infty}^{+\infty} T(E)\left(-\frac{\partial f(E)}{\partial E}\right) dE
$$

At zero temperature ($T \to 0$), the thermal broadening kernel $-\partial f / \partial E$ collapses to a Dirac delta $\delta(E - E_F)$, recovering the quantized conductance $G = G_0\,T(E_F)$ in units of the conductance quantum $G_0 = \frac{2e^2}{h} \approx 7.748 \times 10^{-5}\text{ S}$.

## Discretized Tight-Binding Hamiltonian and Green's Functions

In real space, the single-particle time-independent Schrödinger equation for a wavepacket with position vector $\vec{r}$ and crystal momentum $\mathbf{k}$ reads:

$$
\left[-\frac{\hbar^2}{2m^*} \nabla^2 + U(\vec{r})\right] \psi(\vec{r}) = E\,\psi(\vec{r})
$$

Discretizing a one-dimensional channel onto $N$ lattice sites with spacing $a$ and nearest-neighbor hopping parameter $t_0 = \frac{\hbar^2}{2m^* a^2}$ replaces the second-order partial derivative $\partial^2 \psi / \partial x^2$ with a finite difference, producing an $N \times N$ tridiagonal device Hamiltonian $\mathbf{H}$. For a two-site toy channel with on-site potentials $\varepsilon_1, \varepsilon_2$ and coupling $-t_0$:

$$
\mathbf{H} = \begin{bmatrix} \varepsilon_1 & -t_0 \\ -t_0 & \varepsilon_2 \end{bmatrix}, \qquad
\mathbf{M}_{\text{ref}} = \begin{bmatrix} 1 & 2 \\ 3 & 4 \end{bmatrix}
$$

(In matrix benchmark tests, small $2\times 2$ blocks such as $\mathbf{M}_{\text{ref}}$ also serve as sanity checks for block-inversion routines before scaling up to $N$-site band matrices.)

To couple the finite device to semi-infinite left and right electrodes, we introduce energy-dependent complex **contact self-energy matrices** $\Sigma_L^r(E)$ and $\Sigma_R^r(E)$ alongside the infinitesimal imaginary regulator $i\eta$ ($\eta \to 0^+$, $i = \sqrt{-1}$). The **retarded Green's function** $G^r(E)$ and **advanced Green's function** $G^a(E)$ are defined by:

$$
\begin{aligned}
G^r(E) &= \Bigl[(E + i\eta)\mathbf{I} - \mathbf{H} - \Sigma_L^r(E) - \Sigma_R^r(E)\Bigr]^{-1} \\
G^a(E) &= \bigl[G^r(E)\bigr]^{\dagger}
\end{aligned}
$$

where $(\cdot)^\dagger$ denotes the Hermitian conjugate (conjugate transpose). For a uniform 1D tight-binding lead with hopping $t_0$ and band center $\varepsilon_0$, the exact surface self-energy entry $\sigma^r(E)$ is a piecewise complex function of energy:

$$
\sigma^r(E) = \begin{cases}
\dfrac{E - \varepsilon_0}{2} - i\sqrt{t_0^2 - \left(\dfrac{E - \varepsilon_0}{2}\right)^2}, & |E - \varepsilon_0| \le 2t_0 \\[10pt]
\dfrac{E - \varepsilon_0}{2} - \operatorname{sgn}(E - \varepsilon_0)\sqrt{\left(\dfrac{E - \varepsilon_0}{2}\right)^2 - t_0^2}, & |E - \varepsilon_0| > 2t_0
\end{cases}
$$

Inside the conducting band ($|E - \varepsilon_0| \le 2t_0$), $\operatorname{Im}[\sigma^r(E)] < 0$ represents the finite escape rate of electrons leaking out of the channel into the infinite lead. Outside the band, $\sigma^r(E)$ is purely real and modes become evanescent.

## Broadening Matrices and the Caroli Transmission Formula

From each contact self-energy we extract the Hermitian **level-broadening matrix**:

$$
\Gamma_\alpha(E) = i\Bigl[\Sigma_\alpha^r(E) - \Sigma_\alpha^a(E)\Bigr] = -2\operatorname{Im}\!\bigl[\Sigma_\alpha^r(E)\bigr], \qquad \alpha \in \{L, R\}
$$

Combining the broadening matrices with the retarded and advanced Green's functions yields the famous **Caroli (Fisher–Lee) transmission formula**:

$$
T(E) = \operatorname{Tr}\!\bigl[\Gamma_L(E)\,G^r(E)\,\Gamma_R(E)\,G^a(E)\bigr]
$$

Similarly, the spectral function $A(E) = i\,[G^r(E) - G^a(E)]$ gives the local density of states (LDOS) at lattice site $n$ and the total density of states $\mathcal{D}(E)$ summed across the channel:

$$
\mathcal{D}(E) = \frac{1}{2\pi}\sum_{n=1}^{N} A_{nn}(E) = -\frac{1}{\pi}\operatorname{Im}\!\bigl[\operatorname{Tr}\,G^r(E)\bigr]
$$

Notice how every physical observable—transmission $T(E)$, local density of states $A_{nn}(E)$, and total current $I(V)$—reduces to matrix inversion and trace operations over complex-valued matrices $\mathbb{C}^{N \times N}$[^rga-note].

## Minimal Python Solver for a 1D Resonant Tunneling Barrier

The snippet below evaluates $T(E)$ across an energy grid for a 1D tight-binding chain with a double-barrier resonant tunneling potential using NumPy:

```python
import numpy as np


def lead_self_energy(energy: float, t0: float = 1.0, eps0: float = 0.0) -> complex:
    """Exact retarded surface self-energy for a 1D semi-infinite tight-binding lead."""
    delta = (energy - eps0) / 2.0
    if abs(delta) <= t0:
        return delta - 1j * np.sqrt(t0**2 - delta**2)
    sign = 1.0 if delta > 0 else -1.0
    return delta - sign * np.sqrt(delta**2 - t0**2)


def transmission_1d(energies: np.ndarray, potential: np.ndarray, t0: float = 1.0) -> np.ndarray:
    """Compute Caroli transmission T(E) = Tr[Gamma_L G^r Gamma_R G^a] over an energy grid."""
    n_sites = len(potential)
    h_dev = np.diag(potential.astype(np.complex128))
    off = -t0 * np.ones(n_sites - 1, dtype=np.complex128)
    h_dev += np.diag(off, k=1) + np.diag(off, k=-1)

    ident = np.eye(n_sites, dtype=np.complex128)
    t_vals = np.empty(len(energies), dtype=np.float64)

    for idx, energy in enumerate(energies):
        sigma_val = lead_self_energy(float(energy), t0=t0)
        sigma_l = np.zeros((n_sites, n_sites), dtype=np.complex128)
        sigma_r = np.zeros((n_sites, n_sites), dtype=np.complex128)
        sigma_l[0, 0] = sigma_val
        sigma_r[-1, -1] = sigma_val

        gamma_l = 1j * (sigma_l - sigma_l.conj().T)
        gamma_r = 1j * (sigma_r - sigma_r.conj().T)

        g_r = np.linalg.inv((energy + 1e-12j) * ident - h_dev - sigma_l - sigma_r)
        g_a = g_r.conj().T

        t_vals[idx] = np.real(np.trace(gamma_l @ g_r @ gamma_r @ g_a))

    return t_vals


if __name__ == "__main__":
    # 12-site chain with two symmetric potential barriers forming a quantum well
    u_profile = np.zeros(12)
    u_profile[[3, 4, 7, 8]] = 0.75
    e_grid = np.linspace(-1.95, 1.95, 200)
    t_spec = transmission_1d(e_grid, u_profile, t0=1.0)
    print(f"Peak resonant transmission: {t_spec.max():.4f}")
```

Running this script produces sharp Fabry–Pérot-like transmission peaks reaching $T(E) = 1.0000$ precisely at the quasi-bound resonant energies of the central well—even though the electron energy sits well below the classical barrier height $U_0 = 0.75\,t_0$.

[^rga-note]: Direct dense inversion scales as $O(N^3)$ per energy point. For realistic two- and three-dimensional nanoelectronic devices with thousands of orbitals, production simulators use the **Recursive Green's Function (RGF)** algorithm, exploiting the block-tridiagonal structure of $\mathbf{H}$ to reduce complexity to $O(N_x N_y^3)$.
