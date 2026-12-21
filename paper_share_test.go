package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBodySpan(t *testing.T) {
	cases := []struct{ name, tex, body string }{
		{"article", "\\documentclass{article}\n\\title{T}\n\\begin{document}\n\\maketitle\n\\begin{abstract}\nA.\n\\end{abstract}\n\n\\section{Intro}\nText.\n\n\\bibliographystyle{plain}\n\\bibliography{refs}\n\\end{document}\n", "\n\\section{Intro}\nText.\n\n"},
		// Springer Nature: the abstract before \maketitle, a commented \maketitle later on.
		{"sn", "\\documentclass{sn-jnl}\n\\begin{document}\n\\title{T}\n\\abstract{A.}\n\\keywords{k}\n\\maketitle\n\\section{Intro}\nText. % \\maketitle\n\\backmatter\n\\bmhead{Ack}\n\\bibliography{sn}\n\\end{document}\n", "\\section{Intro}\nText. % \\maketitle\n"},
		{"elsevier", "\\documentclass{elsarticle}\n\\begin{document}\n\\begin{frontmatter}\n\\title{T}\n\\end{frontmatter}\n\\section{A}\nB.\n\\end{document}\n", "\\section{A}\nB.\n"},
		// An \end{abstract} after the first section is the body's own.
		{"late", "\\documentclass{article}\n\\begin{document}\n\\section{A}\n\\begin{abstract}x\\end{abstract}\nB.\n\\printbibliography\n\\end{document}\n", "\\section{A}\n\\begin{abstract}x\\end{abstract}\nB.\n"},
	}
	for _, c := range cases {
		from, to, err := bodySpan(c.tex)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := c.tex[from:to]; got != c.body {
			t.Fatalf("%s: body %q", c.name, got)
		}
	}
	if _, _, err := bodySpan("\\documentclass{article}\nno document\n"); err == nil {
		t.Fatal("no \\begin{document} passed")
	}
}

func TestShareBody(t *testing.T) {
	a, root := project(t)
	p := filepath.Join(root, "paper")
	if _, err := a.NewPaper(root, "article", "Mine", "Me", ""); err != nil {
		t.Fatal(err)
	}
	mine, _ := os.ReadFile(filepath.Join(p, "main.tex"))
	res, err := a.ShareBody(root, "paper/main.tex")
	if err != nil || !res.Moved || res.Lines == 0 {
		t.Fatalf("%+v %v", res, err)
	}
	body, _ := os.ReadFile(filepath.Join(p, "body.tex"))
	main, _ := os.ReadFile(filepath.Join(p, "main.tex"))
	if !strings.Contains(string(body), "\\section{Introduction}") || strings.Contains(string(main), "\\section{Introduction}") || !strings.Contains(string(main), "\\input{body}") {
		t.Fatalf("body:\n%s\nmain:\n%s", body, main)
	}
	// Front matter and the bibliography stay.
	for _, keep := range []string{"\\maketitle", "\\bibliography{refs}", "\\end{document}"} {
		if !strings.Contains(string(main), keep) {
			t.Fatalf("lost %s:\n%s", keep, main)
		}
	}
	// Nothing else in main changed.
	from, to, _ := bodySpan(string(mine))
	if string(main) != string(mine[:from])+"\\input{body}\n\n"+string(mine[to:]) {
		t.Fatalf("main:\n%s", main)
	}
	if _, err := a.ShareBody(root, "paper/main.tex"); err == nil {
		t.Fatal("shared twice")
	}
	// A second template: its sample text gives way to the shared body, which stays as it is.
	if _, err := a.NewPaper(root, "ieeetran", "Mine", "Me", "ieee"); err != nil {
		t.Fatal(err)
	}
	res, err = a.ShareBody(root, "paper/ieee/main.tex")
	if err != nil || res.Moved {
		t.Fatalf("%+v %v", res, err)
	}
	again, _ := os.ReadFile(filepath.Join(p, "body.tex"))
	ieee, _ := os.ReadFile(filepath.Join(p, "ieee", "main.tex"))
	if len(res.OtherBib) != 0 {
		t.Fatalf("refs.bib reported: %v", res.OtherBib)
	}
	if string(again) != string(body) || !strings.Contains(string(ieee), "\\input{body}") || strings.Contains(string(ieee), "\\section{") {
		t.Fatalf("ieee:\n%s", ieee)
	}
}

// A template that cites from its own sample bibliography says so.
func TestShareBodyOtherBib(t *testing.T) {
	a, root := project(t)
	if _, err := a.NewPaper(root, "article", "Mine", "Me", ""); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(root, "paper", "sn"), 0o755)
	os.WriteFile(filepath.Join(root, "paper", "sn", "sn-bibliography.bib"), nil, 0o644)
	os.WriteFile(filepath.Join(root, "paper", "sn", "sn.tex"), []byte("\\documentclass{sn-jnl}\n\\begin{document}\n\\maketitle\n\\section{S}\nSample.\n\\bibliography{sn-bibliography}\n\\end{document}\n"), 0o644)
	res, err := a.ShareBody(root, "paper/sn/sn.tex")
	if err != nil || len(res.OtherBib) != 1 || res.OtherBib[0] != "sn-bibliography.bib" {
		t.Fatalf("%+v %v", res, err)
	}
}

// Two templates build the same shared text.
func TestShareBodyBuildsReal(t *testing.T) {
	exe := testTectonic(t)
	if exe == "" {
		t.Skip("no tectonic")
	}
	a, root := project(t)
	if _, err := a.NewPaper(root, "article", "Mine", "Me", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ShareBody(root, "paper/main.tex"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.NewPaper(root, "ieeetran", "Mine", "Me", "ieee"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ShareBody(root, "paper/ieee/main.tex"); err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"paper/main.tex", "paper/ieee/main.tex"} {
		res, err := buildPaper(exe, root, m, nil)
		if err != nil || !res.OK {
			t.Fatalf("%s: %+v %v\n%s", m, res.Problems, err, res.Output)
		}
		for _, p := range res.Problems {
			if p.Level == "error" {
				t.Fatalf("%s: %+v", m, p)
			}
		}
	}
}
