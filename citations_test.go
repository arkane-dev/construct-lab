package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCitesIn(t *testing.T) {
	tex := "As shown \\citep[p.~3]{smith2020, jones2019}.\n" +
		"% \\cite{commented}\n" +
		"50\\% of \\textcite{lee2021}\\nocite{*}\\citestyle{plain}\n" +
		"é \\cite{multi,\n  line}\n\\end{document}\n\\cite{after}\n"
	var got []string
	for _, u := range citesIn(tex, "paper/main.tex") {
		got = append(got, fmt.Sprintf("%s@%d:%d", u.Key, u.Line, u.Col))
	}
	want := []string{"smith2020@1:22", "jones2019@1:33", "lee2021@3:18", "multi@4:8", "line@5:2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	// The column is where the key starts in the line, counted as the editor counts.
	lines := strings.Split(tex, "\n")
	if c := strings.Index(lines[0], "jones2019"); c != 33 {
		t.Fatalf("test text moved: %d", c)
	}
}

func TestBibKeysAndFiles(t *testing.T) {
	keys := bibKeys("@string{x = {y}}\n@Article{ a2020 ,\n title={T}}\n@comment{no}\n@misc(b-1:2,\n)")
	if !reflect.DeepEqual(keys, map[string]bool{"a2020": true, "b-1:2": true}) {
		t.Fatalf("keys %v", keys)
	}
	files := bibFilesIn("\\bibliography{refs, more.bib}\n%\\bibliography{old}\n\\addbibresource[label=x]{extra.bib}")
	if !reflect.DeepEqual(files, []string{"refs.bib", "more.bib", "extra.bib"}) {
		t.Fatalf("files %v", files)
	}
}

func TestSuggestKeys(t *testing.T) {
	lib := []libPaper{
		{Key: "smith2020deep", Title: "Deep", Authors: []string{"Smith, Ann"}, Year: 2020},
		{Key: "smyth2021", Authors: []string{"Smyth, B"}, Year: 2021},
		{Key: "zhou2018graphs", Authors: []string{"Zhou, C"}, Year: 2018},
		{Key: "Smith2020", Year: 2020},
	}
	got := suggestKeys("smith2020", lib)
	var keys []string
	for _, s := range got {
		keys = append(keys, s.Key)
	}
	if !reflect.DeepEqual(keys, []string{"Smith2020", "smith2020deep", "smyth2021"}) {
		t.Fatalf("got %v", keys)
	}
	if s := suggestKeys("qqqq", lib); len(s) != 0 {
		t.Fatalf("nothing is close, got %v", s)
	}
}

// fakeLibrary answers libraryCall from a fixed set of papers and records what was asked.
func fakeLibrary(t *testing.T, papers map[string]string, fail bool) *[]string {
	var calls []string
	old := libraryCall
	libraryCall = func(_ *App, method, path, body string) (string, error) {
		calls = append(calls, method+" "+path+" "+body)
		if fail {
			return "", errors.New("the Python service is starting")
		}
		switch {
		case path == "/library/papers":
			var list []string
			for k := range papers {
				list = append(list, fmt.Sprintf(`{"key":%q,"title":"T","authors":["Smith, A"],"year":2020}`, k))
			}
			return "[" + strings.Join(list, ",") + "]", nil
		case strings.HasPrefix(path, "/library/export/bibtex?keys="):
			q, _ := url.ParseQuery(strings.TrimPrefix(path, "/library/export/bibtex?"))
			var out []string
			for _, k := range strings.Split(q.Get("keys"), ",") {
				if e, ok := papers[k]; ok {
					out = append(out, e)
				}
			}
			return strings.Join(out, "\n"), nil
		}
		return `{"ok":true}`, nil
	}
	t.Cleanup(func() { libraryCall = old })
	return &calls
}

func TestCheckCitations(t *testing.T) {
	a, root := project(t)
	paper := filepath.Join(root, "paper")
	os.MkdirAll(filepath.Join(paper, "sections"), 0o755)
	os.WriteFile(filepath.Join(paper, "main.tex"), []byte("\\documentclass{article}\n\\begin{document}\n\\cite{mine,smith2020}\n\\input{sections/intro}\n\\bibliography{refs}\n\\end{document}\n"), 0o644)
	os.WriteFile(filepath.Join(paper, "sections", "intro.tex"), []byte("See \\citet{smith2020} and \\cite{smith202}.\n"), 0o644)
	hand := "@article{mine,\n  title = {Edited {by} hand},\n}"
	os.WriteFile(filepath.Join(paper, "refs.bib"), []byte(hand), 0o644)
	calls := fakeLibrary(t, map[string]string{
		"smith2020": "@article{smith2020,\n  title = {From the library}\n}\n",
		"mine":      "@article{mine,\n  title = {Library copy}\n}\n",
	}, false)

	c := a.checkCitations(root, "")
	if !c.Library || c.Bib != "paper/refs.bib" || !reflect.DeepEqual(c.Added, []string{"smith2020"}) {
		t.Fatalf("got %+v", c)
	}
	if len(c.Unknown) != 1 || c.Unknown[0].Key != "smith202" || c.Unknown[0].File != "paper/sections/intro.tex" || c.Unknown[0].Line != 1 {
		t.Fatalf("unknown %+v", c.Unknown)
	}
	if len(c.Unknown[0].Suggest) == 0 || c.Unknown[0].Suggest[0].Key != "smith2020" {
		t.Fatalf("suggestions %+v", c.Unknown[0].Suggest)
	}
	bib, _ := os.ReadFile(filepath.Join(paper, "refs.bib"))
	if !strings.HasPrefix(string(bib), hand+"\n\n@article{smith2020,") || strings.Contains(string(bib), "Library copy") {
		t.Fatalf("refs.bib:\n%s", bib)
	}
	p, _ := readProject(root)
	joined := strings.Join(*calls, "\n")
	if !strings.Contains(joined, "POST /library/collections/"+p.Meta.ID+"/add {\"keys\":[\"mine\",\"smith2020\"]}") {
		t.Fatalf("calls:\n%s", joined)
	}

	// A second check adds nothing: the entry is there now.
	*calls = nil
	c = a.checkCitations(root, "")
	if len(c.Added) != 0 || strings.Contains(strings.Join(*calls, "\n"), "export") {
		t.Fatalf("second check: %+v %v", c, *calls)
	}
}

func TestCheckCitationsWithoutLibrary(t *testing.T) {
	a, root := project(t)
	paper := filepath.Join(root, "paper")
	os.MkdirAll(paper, 0o755)
	os.WriteFile(filepath.Join(paper, "main.tex"), []byte("\\addbibresource{lit/refs.bib}\n\\cite{x}\n"), 0o644)
	fakeLibrary(t, nil, true)
	c := a.checkCitations(root, "")
	if c.Library || c.Bib != "paper/lit/refs.bib" || len(c.Unknown) != 1 || len(c.Added) != 0 {
		t.Fatalf("got %+v", c)
	}
	if _, err := os.Stat(filepath.Join(paper, "lit", "refs.bib")); !os.IsNotExist(err) {
		t.Fatal("nothing should be written without the library")
	}
}

func TestDropCovered(t *testing.T) {
	ps := []TexProblem{
		{Level: "warning", Message: "LaTeX: Citation `smith202' on page 1 undefined."},
		{Level: "warning", Message: `No entry for "smith202" in the .bib file.`},
		{Level: "warning", Message: "LaTeX: Citation `other' on page 1 undefined."},
		{Level: "error", Message: "Undefined control sequence `smith202'"},
		{Level: "warning", Message: "Citation 'smith202' on page 1 undefined"},
	}
	got := dropCovered(ps, []CiteUse{{Key: "smith202"}})
	if len(got) != 2 || got[0].Message != ps[2].Message || got[1].Level != "error" {
		t.Fatalf("got %+v", got)
	}
}

func TestTexUnicode(t *testing.T) {
	in := "BF₁₀ = 3.2, η² = .04, χ²(1) = 5, ω², ε, κ, ρ, τ, θ, α, β, δ, μ, σ, d ≥ 0.2, ≤, ±, ×, ∞, −0.3, Mₛ, 0.3 → 0.25"
	out := texUnicode(texSpecial.Replace(in))
	for _, c := range out {
		if c > 127 {
			t.Fatalf("%q left in %s", c, out)
		}
	}
	if !strings.Contains(out, `BF\textsubscript{10}`) || !strings.Contains(out, `\ensuremath{\chi}\textsuperscript{2}(1)`) {
		t.Fatal(out)
	}
	exe := testTectonic(t)
	if exe == "" {
		t.Skip("no tectonic")
	}
	_, root := project(t)
	os.MkdirAll(filepath.Join(root, "paper"), 0o755)
	os.WriteFile(filepath.Join(root, "paper", "main.tex"), []byte("\\documentclass{article}\n\\begin{document}\n"+out+"\n\nRaw: η₀\n\\end{document}\n"), 0o644)
	res, err := buildPaper(exe, root, "paper/main.tex", func(string, int) {})
	if err != nil || !res.OK {
		t.Fatalf("%v %+v", err, res)
	}
	// Only the raw line's two characters are missing, each reported once.
	var miss []string
	for _, p := range res.Problems {
		if strings.Contains(p.Message, "missing from the PDF") {
			miss = append(miss, p.Message)
		}
	}
	if len(miss) != 2 || !strings.Contains(miss[0], "η (U+03B7)") || !strings.Contains(miss[1], "₀ (U+2080)") {
		t.Fatalf("missing: %v", miss)
	}
}

func TestTexClosure(t *testing.T) {
	root := t.TempDir()
	w := func(rel, text string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	w("paper/main.tex", "\\input{intro}\n\\include{sections/method}\n% \\input{old}\n\\input{../../outside}\n")
	w("paper/intro.tex", "\\input{main}") // a loop ends
	w("paper/sections/method.tex", "\\cite{a}")
	w("paper/old.tex", "")
	w("paper/other-paper.tex", "\\cite{b}")
	got := strings.Join(texClosure(root, "paper/main.tex"), " ")
	if got != "paper/intro.tex paper/main.tex paper/sections/method.tex" {
		t.Fatal(got)
	}
}

// Citations shown as examples, in \verb or a verbatim environment, aren't read.
func TestCitesInVerbatim(t *testing.T) {
	text := "An example of \\verb+\\cite{...}+: \\cite{bib1}. And \\verb*|\\citep{x}| then \\citep{bib2}.\n\\begin{verbatim}\n\\cite{inside}\n\\end{verbatim}\n\\cite{bib3}\n"
	var keys []string
	for _, u := range citesIn(text, "paper/main.tex") {
		keys = append(keys, fmt.Sprintf("%s@%d:%d", u.Key, u.Line, u.Col))
	}
	if got := strings.Join(keys, " "); got != "bib1@1:39 bib2@1:80 bib3@5:6" {
		t.Fatalf("%s", got)
	}
}
