package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// A small hand-made file: one page, a paragraph line whose box says line 5 (where the
// paragraph ended) and whose words say lines 3 and 4.
const tinySynctex = `SyncTeX Version:1
Input:1:/p/paper/main.tex
Input:2:
Output:pdf
Magnification:1000
Unit:1
X Offset:0
Y Offset:0
Content:
!100
{1
[1,1:4736287,49328948:30785865,44592661,0
(1,5:4736287,9000000:30785865,500000,100000
g1,3:5000000,9000000
k2,9:6000000,9000000:1000
g1,4:20000000,9000000
)
(1,8:4736287,12000000:30785865,500000,100000
h1,8:4736287,12000000:0,0,0
)
]
}1
Input:3:./sections/intro.tex
Postamble:
Count:7
`

func TestSynctexTiny(t *testing.T) {
	sd, err := parseSynctex(strings.NewReader(tinySynctex), "/p/paper/build")
	if err != nil {
		t.Fatal(err)
	}
	if sd.inputs[3] != filepath.Clean("/p/paper/sections/intro.tex") || sd.inputs[2] != "" {
		t.Fatalf("inputs: %v", sd.inputs)
	}
	bp := func(sp float64) float64 { return sp / spPerBP }
	// Line 3 is in the first typeset line: its box.
	b := sd.toPDF("/p/paper/main.tex", 3)
	if len(b) != 1 || b[0].Page != 1 || math.Abs(b[0].X-72) > 0.01 || math.Abs(b[0].Y-bp(9000000-500000)) > 0.01 || math.Abs(b[0].H-bp(600000)) > 0.01 {
		t.Fatalf("line 3: %+v", b)
	}
	// Line 6 has nothing: the next line with a record (8) is used.
	if b := sd.toPDF("/p/paper/main.tex", 6); len(b) != 1 || math.Abs(b[0].Y-bp(12000000-500000)) > 0.01 {
		t.Fatalf("line 6: %+v", b)
	}
	if b := sd.toPDF("/p/paper/other.tex", 3); b != nil {
		t.Fatalf("another file: %+v", b)
	}
	// Back: a point after the second word gives its line, 4. One between the words, 3; the
	// kern from a file outside the project (tag 2) is passed over. Before the first word, the
	// first word's line, 3, not the box's (5, where the paragraph ended).
	y := bp(9000000)
	for _, c := range []struct {
		x    float64
		want int
	}{{bp(21000000), 4}, {bp(6500000), 3}, {bp(4800000), 3}} {
		f, l, ok := sd.toSource(1, c.x, y)
		if !ok || f != "/p/paper/main.tex" || l != c.want {
			t.Errorf("x=%.1f: %s:%d %v, want line %d", c.x, f, l, ok, c.want)
		}
	}
	// Below everything: the nearest box, the second line.
	if _, l, _ := sd.toSource(1, 100, 700); l != 8 {
		t.Errorf("below: line %d", l)
	}
}

// The real thing: a two-file paper built by Tectonic, checked against the synctex program
// from TeX Live. Skipped when either is missing.
func TestSynctexAgainstCLI(t *testing.T) {
	exe, _ := filepath.Abs(filepath.Join("spike", "bin", "tectonic"))
	if _, err := os.Stat(exe); err != nil {
		t.Skip("no tectonic")
	}
	cli, err := exec.LookPath("synctex")
	if err != nil {
		t.Skip("no synctex program")
	}
	a, root := project(t)
	if _, err := a.NewPaper(root, "article", "Sync", "Me", ""); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "paper")
	var body strings.Builder
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&body, "Sentence %d of the method says something about agents and trust.\n", i)
		if i%6 == 5 {
			body.WriteString("\n")
		}
	}
	body.WriteString("\\begin{equation}\n  a^2 + b^2 = c^2\n\\end{equation}\n")
	os.MkdirAll(filepath.Join(dir, "sections"), 0o755)
	os.WriteFile(filepath.Join(dir, "sections", "method.tex"), []byte(body.String()), 0o644)
	tex, _ := os.ReadFile(filepath.Join(dir, "main.tex"))
	intro := strings.Repeat("The introduction runs on for a while, so the paper has more than one page of text.\n", 30)
	tex = bytes.Replace(tex, []byte("\\section{Introduction}\\label{sec:intro}\n"), []byte("\\section{Introduction}\\label{sec:intro}\n"+intro), 1)
	tex = bytes.Replace(tex, []byte("\\section{Method}\\label{sec:method}\n"), []byte("\\section{Method}\\label{sec:method}\n\\input{sections/method}\n"), 1)
	os.WriteFile(filepath.Join(dir, "main.tex"), tex, 0o644)
	res, err := buildPaper(exe, root, "paper/main.tex", nil)
	if err != nil || !res.OK {
		t.Fatalf("build: %v %+v", err, res.Problems)
	}
	sd, err := loadSynctex(root, "paper/main.tex")
	if err != nil {
		t.Fatal(err)
	}
	pdf := filepath.Join(dir, "build", "main.pdf")
	num := func(out, key string) float64 {
		m := regexp.MustCompile(`(?m)^` + key + `:(-?[\d.]+)`).FindStringSubmatch(out)
		if m == nil {
			return math.NaN()
		}
		v, _ := strconv.ParseFloat(m[1], 64)
		return v
	}

	// Source → PDF, every line of both files.
	files := map[string]int{filepath.Join(dir, "main.tex"): strings.Count(string(tex), "\n"), filepath.Join(dir, "sections", "method.tex"): strings.Count(body.String(), "\n")}
	agree, total := 0, 0
	for f, lines := range files {
		for l := 1; l <= lines; l++ {
			out, _ := exec.Command(cli, "view", "-i", fmt.Sprintf("%d:0:%s", l, f), "-o", pdf).CombinedOutput()
			page := num(string(out), "Page")
			if math.IsNaN(page) {
				continue // the CLI has nothing for this line either
			}
			total++
			v := num(string(out), "v")
			ok := false
			bs := sd.toPDF(f, l)
			for _, b := range bs {
				ok = ok || (float64(b.Page) == page && v >= b.Y-1 && v <= b.Y+b.H+1)
			}
			if ok {
				agree++
			} else if testing.Verbose() {
				t.Logf("%s:%d: synctex page %g v %.1f, ours %+v", filepath.Base(f), l, page, v, bs)
			}
		}
	}
	t.Logf("source → PDF: %d of %d lines agree with synctex", agree, total)
	// The rest are blank lines. TeX records a paragraph's end on the blank line after it, so
	// ours shows that paragraph's last line, where synctex shows the next text.
	if total < 50 || float64(agree) < 0.9*float64(total) {
		t.Errorf("source → PDF: only %d of %d agree", agree, total)
	}

	// PDF → source, on a grid over the text of each page.
	agree, total = 0, 0
	pages := 0
	for _, n := range sd.nodes {
		pages = max(pages, n.page)
	}
	if pages < 2 {
		t.Fatalf("the test paper has %d page", pages)
	}
	for p := 1; p <= pages; p++ {
		for y := 80.0; y < 720; y += 23 {
			for x := 100.0; x < 520; x += 97 {
				out, _ := exec.Command(cli, "edit", "-o", fmt.Sprintf("%d:%g:%g:%s", p, x, y, pdf)).CombinedOutput()
				want := num(string(out), "Line")
				m := regexp.MustCompile(`(?m)^Input:(.+)$`).FindStringSubmatch(string(out))
				if math.IsNaN(want) || m == nil {
					continue
				}
				total++
				f, l, ok := sd.toSource(p, x, y)
				if ok && samePath(f, m[1]) && math.Abs(float64(l)-want) <= 1 {
					agree++
				} else if testing.Verbose() {
					t.Logf("page %d (%g,%g): synctex %s:%g, ours %s:%d", p, x, y, filepath.Base(m[1]), want, filepath.Base(f), l)
				}
			}
		}
	}
	t.Logf("PDF → source: %d of %d points agree with synctex (to within a line)", agree, total)
	// The rest are points between two typeset lines (either is fair), the page number (it
	// records the file being read when the page went out) and the box around an equation.
	if total < 30 || float64(agree) < 0.85*float64(total) {
		t.Errorf("PDF → source: only %d of %d agree", agree, total)
	}
}

func gzipped(s string) []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write([]byte(s))
	w.Close()
	return b.Bytes()
}

func TestSyncBindings(t *testing.T) {
	a, root := project(t)
	os.MkdirAll(filepath.Join(root, "paper", "build"), 0o755)
	os.WriteFile(filepath.Join(root, "paper", "main.tex"), []byte("\\documentclass{article}\n"), 0o644)
	if _, err := a.SyncToPDF(root, "paper/main.tex", "paper/main.tex", 1); err == nil || !strings.Contains(err.Error(), "Build the paper first") {
		t.Fatalf("no file yet: %v", err)
	}
	main := filepath.Join(root, "paper", "main.tex")
	s := strings.ReplaceAll(tinySynctex, "/p/paper/main.tex", main)
	os.WriteFile(filepath.Join(root, "paper", "build", "main.synctex.gz"), gzipped(s), 0o644)
	b, err := a.SyncToPDF(root, "paper/main.tex", "paper/main.tex", 3)
	if err != nil || len(b) != 1 {
		t.Fatalf("%+v %v", b, err)
	}
	spot, err := a.SyncToSource(root, "paper/main.tex", 1, 310, 9000000/spPerBP)
	if err != nil || spot != (SyncSpot{File: "paper/main.tex", Line: 4}) {
		t.Fatalf("%+v %v", spot, err)
	}
	if b, err := a.SyncToPDF(root, "paper/main.tex", "paper/refs.bib", 1); err != nil || len(b) != 0 {
		t.Fatalf("a file with no records: %+v %v", b, err)
	}
}

func TestMathStart(t *testing.T) {
	doc := strings.Split(`Text before.
\begin{equation}
  E = mc^2
  \label{eq:one}
\end{equation}
After.
\begin{align}
  a &= b \\[2pt]
  c &= d
\end{align}
\[ x = y
\]
$$
z
$$`, "\n")
	for in, want := range map[int]int{5: 3, 10: 8, 12: 11, 15: 14, 6: 6, 1: 1, 99: 99} {
		if got := mathStart(doc, in); got != want {
			t.Errorf("line %d: got %d, want %d", in, got, want)
		}
	}
}

func TestPageFurniture(t *testing.T) {
	// A page: the page box, the text block and the footer carry the page's place (tag 1, line
	// 34). A text line whose box also says 34 holds words from lines 30 and 31.
	data := `SyncTeX Version:1
Input:1:/p/main.tex
Output:pdf
Magnification:1000
Unit:1
X Offset:0
Y Offset:0
Content:
{1
[1,34:0,800:600,800,0
[1,34:72,740:400,700,0
(1,34:72,700:400,10,2
g1,30:80,700
g1,31:200,700
)
(1,34:72,730:400,10,2
g1,34:80,730
)
]
(1,34:72,760:400,8,0
x1,34:300,760
)
]
}1
`
	sd, err := parseSynctex(strings.NewReader(data), "/p")
	if err != nil {
		t.Fatal(err)
	}
	bp := func(sp float64) float64 { return sp / spPerBP }
	if _, l, ok := sd.toSource(1, bp(250), bp(698)); !ok || l != 31 {
		t.Fatalf("text line: %d %v", l, ok)
	}
	// The last line holds only words from the line TeX was reading at ship-out. It's text.
	if _, l, ok := sd.toSource(1, bp(250), bp(728)); !ok || l != 34 {
		t.Fatalf("last line: %d %v", l, ok)
	}
	if _, _, ok := sd.toSource(1, bp(300), bp(756)); ok {
		t.Fatal("the footer jumped somewhere")
	}
}
