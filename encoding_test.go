package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyText(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"add \x93Numbered\x94 \x96 caf\xe9\r\n", "add “Numbered” – café\r\n", true},
		{"plain UTF-8 “quotes”", "", false},     // already UTF-8
		{"bin\x00ary \x93", "", false},          // a NUL: binary
		{"ctl \x01 \x93", "", false},            // a control character
		{"undefined \x81 byte \x93", "", false}, // a byte Windows-1252 leaves undefined
	}
	for _, c := range cases {
		got, ok := legacyText([]byte(c.in))
		if ok != c.ok || got != c.want {
			t.Fatalf("%q: %q %v", c.in, got, ok)
		}
	}
}

func TestConvertToUTF8(t *testing.T) {
	a, root := project(t)
	p := filepath.Join(root, "paper", "old.tex")
	os.WriteFile(p, []byte("% \x93Numbered\x94\n\\documentclass{article}\n"), 0o644)
	ft, err := a.ReadText(root, "paper/old.tex")
	if err != nil || !ft.Binary || ft.Encoding != "windows-1252" {
		t.Fatalf("%+v %v", ft, err)
	}
	if _, err := a.ConvertToUTF8(root, "paper/old.tex", ft.Mod-1); err == nil {
		t.Fatal("converted over a newer file")
	}
	ft, err = a.ConvertToUTF8(root, "paper/old.tex", ft.Mod)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "% “Numbered”\n\\documentclass{article}\n" {
		t.Fatalf("%q", b)
	}
	if ft, _ := a.ReadText(root, "paper/old.tex"); ft.Binary || ft.Encoding != "" {
		t.Fatalf("still: %+v", ft)
	}
	if _, err := a.ConvertToUTF8(root, "paper/old.tex", 0); err == nil {
		t.Fatal("converted UTF-8 again")
	}
}

// A template's .tex and .bib files come in as UTF-8. Its styles stay byte for byte.
func TestImportConvertsLegacyText(t *testing.T) {
	a, root := project(t)
	src := zipFiles(t, map[string]string{
		"t/sn-article.tex": "% \x93Numbered\x94\n\\documentclass{sn-jnl}\n",
		"t/refs.bib":       "@misc{a, title={Caf\xe9}}\n",
		"t/bst/sn.bst":     "% \x93x\x94\n",
	})
	imp, err := a.ImportPaperTemplate(root, src, "sn")
	if err != nil {
		t.Fatal(err)
	}
	if len(imp.Converted) != 2 || imp.Converted[0] != "paper/sn/refs.bib" || imp.Converted[1] != "paper/sn/sn-article.tex" {
		t.Fatalf("converted: %v", imp.Converted)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "paper", "sn", "bst", "sn.bst")); string(b) != "% \x93x\x94\n" {
		t.Fatalf("bst changed: %q", b)
	}
	// Importing again finds the same files: nothing new, no clash.
	if imp, err := a.ImportPaperTemplate(root, src, "sn"); err != nil || len(imp.Files) != 0 {
		t.Fatalf("again: %v %v", imp.Files, err)
	}
}
