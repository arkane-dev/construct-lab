package main

// Group-sequential boundaries by Lan-DeMets alpha spending, for plans that look at the data
// before the planned sample is in. Each look spends part of alpha. The boundary at a look is the
// z beyond which the chance of a first crossing, under the null, equals what that look spends.
// The chance is found by recursive numerical integration over the paths that haven't crossed yet
// (Armitage, McPherson and Rowe, 1969; Jennison and Turnbull, 2000, ch. 19). The z statistics at
// information fractions s < t correlate by sqrt(s/t).

import (
	"fmt"
	"math"
)

// spendingName names the spending functions a plan can pick.
var spendingName = map[string]string{
	"obf":    "O'Brien-Fleming-type",
	"pocock": "Pocock-type",
}

// spent is the alpha used up by information fraction t (Lan and DeMets, 1983).
func spent(kind string, alpha, t float64) float64 {
	if t >= 1 {
		return alpha
	}
	if t <= 0 {
		return 0
	}
	switch kind {
	case "obf":
		z := normQuantile(1 - alpha/2)
		return 2 * (1 - normCDF(z/math.Sqrt(t)))
	case "pocock":
		return alpha * math.Log(1+(math.E-1)*t)
	}
	return alpha
}

// Boundary is one look's critical z and the nominal p that crossing it means.
type Boundary struct {
	T        float64 `json:"t"`        // information fraction
	Z        float64 `json:"z"`        // +Inf when the look spends nothing
	NominalP float64 `json:"nominalP"` // one- or two-sided, as the design
	Spent    float64 `json:"spent"`    // alpha used up to and including this look
}

// boundaries finds the critical values at the given fractions, which must increase and end at
// or before 1. alpha is one-sided, or the total of both tails when twoSided, with half spent on
// each side.
func boundaries(kind string, alpha float64, ts []float64, twoSided bool) ([]Boundary, error) {
	tails := 1.0
	if twoSided {
		tails = 2
	}
	out := make([]Boundary, len(ts))
	var grid, dens []float64 // the paths still going at the last look: z values and sub-density
	prevT, prevSpent := 0.0, 0.0
	for k, t := range ts {
		if t <= prevT || t > 1+1e-12 {
			return nil, fmt.Errorf("information fractions must increase and stay within 1, got %v", ts)
		}
		// Two-sided designs spend alpha/2 on each side, as ldbounds and gsDesign do.
		cum := tails * spent(kind, alpha/tails, t)
		inc := cum - prevSpent
		var c float64
		switch {
		case inc <= 1e-15:
			c = math.Inf(1)
		case k == 0:
			c = normQuantile(1 - inc/tails)
		default:
			sq, sp, sd := math.Sqrt(t), math.Sqrt(prevT), math.Sqrt(t-prevT)
			exit := func(c float64) float64 {
				var s float64
				for i, u := range grid {
					up := 1 - normCDF((c*sq-u*sp)/sd)
					if twoSided {
						up += normCDF((-c*sq - u*sp) / sd)
					}
					s += dens[i] * up
				}
				return s
			}
			lo, hi := 0.0, 12.0
			if exit(hi) > inc {
				c = hi
			} else {
				for range 100 {
					mid := (lo + hi) / 2
					if exit(mid) > inc {
						lo = mid
					} else {
						hi = mid
					}
				}
				c = (lo + hi) / 2
			}
		}
		p := tails * (1 - normCDF(c))
		out[k] = Boundary{T: t, Z: c, NominalP: p, Spent: cum}

		// The sub-density of the paths that go on, on a grid with Simpson weights folded in.
		top := math.Min(c, 10)
		bot := -10.0
		if twoSided {
			bot = -top
		}
		n := int((top-bot)/0.01) | 1
		if n < 3 {
			n = 3
		}
		h := (top - bot) / float64(n-1)
		ng, nd := make([]float64, n), make([]float64, n)
		for i := range ng {
			z := bot + float64(i)*h
			ng[i] = z
			var f float64
			if k == 0 {
				f = normPDF(z)
			} else {
				sq, sp, sd := math.Sqrt(t), math.Sqrt(prevT), math.Sqrt(t-prevT)
				for j, u := range grid {
					f += dens[j] * normPDF((z*sq-u*sp)/sd) * sq / sd
				}
			}
			w := 2.0
			switch {
			case i == 0 || i == n-1:
				w = 1
			case i%2 == 1:
				w = 4
			}
			nd[i] = f * w * h / 3
		}
		grid, dens = ng, nd
		prevT, prevSpent = t, cum
	}
	return out, nil
}

func normPDF(z float64) float64 { return math.Exp(-z*z/2) / math.Sqrt(2*math.Pi) }
func normCDF(z float64) float64 { return 0.5 * math.Erfc(-z/math.Sqrt2) }

// normQuantile inverts normCDF.
func normQuantile(p float64) float64 { return -math.Sqrt2 * math.Erfcinv(2*p) }
