package main

// Shared text. Each journal template has its own main file, with its own front matter and
// bibliography style. The body (sections, figures, tables) can live once in paper/body.tex,
// which each main file pulls in with \input{body}. Every template then builds the same text.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const sharedBody = "body.tex"

var (
	// The front matter ends at the last of these before the first section.
	frontEnd = regexp.MustCompile(`\\maketitle\b|\\end\{(abstract|frontmatter|IEEEkeywords|keywords)\}`)
	// The body ends at the first of these, each at the start of a line.
	bodyEnd   = regexp.MustCompile(`(?m)^[ \t]*\\(bibliographystyle\{|bibliography\{|printbibliography|begin\{thebibliography\}|backmatter\b|end\{document\})`)
	firstSect = regexp.MustCompile(`(?m)^[ \t]*\\(section|chapter)\*?\{`)
	beginDoc  = regexp.MustCompile(`\\begin\{document\}`)
	inputBody = regexp.MustCompile(`\\input\s*\{\s*body(\.tex)?\s*\}`)
)

// bodySpan finds the body of a LaTeX document: from the line after its front matter to the
// line before its bibliography or \end{document}. Comments count as text, so a commented
// \maketitle can't move it: the positions come from a copy with comments blanked.
func bodySpan(tex string) (int, int, error) {
	clean := stripComments(tex)
	b := beginDoc.FindStringIndex(clean)
	if b == nil {
		return 0, 0, errors.New("it has no \\begin{document}")
	}
	from := b[1]
	limit := len(clean)
	if s := firstSect.FindStringIndex(clean[from:]); s != nil {
		limit = from + s[0]
	}
	for _, m := range frontEnd.FindAllStringIndex(clean[from:limit], -1) {
		from = b[1] + m[1]
	}
	// Start on the next line.
	if nl := strings.IndexByte(clean[from:], '\n'); nl >= 0 {
		from += nl + 1
	}
	e := bodyEnd.FindStringIndex(clean[from:])
	if e == nil {
		return 0, 0, errors.New("it has no \\end{document}")
	}
	return from, from + e[0], nil
}

// ShareResult says what ShareBody did.
type ShareResult struct {
	Moved bool `json:"moved"` // the body went into paper/body.tex, which wasn't there
	Lines int  `json:"lines"` // lines of the main file's body moved, or replaced by the shared one
	// The .bib files main names, when that isn't paper/refs.bib: a template's sample
	// bibliography, say, which the shared text's citations aren't in.
	OtherBib []string `json:"otherBib"`
}

// ShareBody makes main use paper/body.tex. If there's no paper/body.tex yet, main's body goes
// into it. If there is, main's body (a template's sample text, say) is replaced by it. Either
// way main's body becomes \input{body}. Front matter and bibliography stay in main.
func (a *App) ShareBody(root, main string) (ShareResult, error) {
	if _, err := mainDir(root, main); err != nil {
		return ShareResult{}, err
	}
	return shareBody(root, main)
}

func shareBody(root, main string) (ShareResult, error) {
	full := filepath.Join(filepath.Clean(root), filepath.FromSlash(main))
	b, err := os.ReadFile(full)
	if err != nil {
		return ShareResult{}, err
	}
	tex := string(b)
	if inputBody.MatchString(stripComments(tex)) {
		return ShareResult{}, fmt.Errorf("%s already uses the shared text", main)
	}
	from, to, err := bodySpan(tex)
	if err != nil {
		return ShareResult{}, fmt.Errorf("couldn't find the body of %s: %w", main, err)
	}
	body := strings.TrimSpace(tex[from:to])
	res := ShareResult{Lines: strings.Count(tex[from:to], "\n")}
	shared := filepath.Join(filepath.Clean(root), "paper", sharedBody)
	if _, err := os.Stat(shared); errors.Is(err, os.ErrNotExist) {
		if body == "" {
			return ShareResult{}, fmt.Errorf("%s has no body to share", main)
		}
		head := "% The paper's text, shared by every template's main file through \\input{body}.\n% Front matter and the bibliography style stay in each main file.\n\n"
		if err := os.WriteFile(shared, []byte(head+body+"\n"), 0o644); err != nil {
			return ShareResult{}, err
		}
		res.Moved = true
	} else if err != nil {
		return ShareResult{}, err
	}
	res.OtherBib = []string{}
	refs := filepath.Join(filepath.Dir(shared), "refs.bib")
	if _, err := os.Stat(refs); err == nil {
		for _, b := range bibFilesIn(tex) {
			if findInPaper(root, b, filepath.Dir(full), filepath.Dir(shared)) != refs {
				res.OtherBib = append(res.OtherBib, b)
			}
		}
	}
	out := tex[:from] + "\\input{body}\n\n" + tex[to:]
	if err := os.WriteFile(full, []byte(out), 0o644); err != nil {
		return res, err
	}
	return res, nil
}
