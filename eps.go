package main

// EPS figures. Tectonic can't read PostScript: its PDF stage leaves an EPS figure out, or stops
// and writes no PDF. Journal templates often ship one as their sample figure. The app finds
// each one the paper includes, and converts it to PDF with Ghostscript when that's installed.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

var includeEPS = regexp.MustCompile(`(\\includegraphics\s*(?:\[[^\]]*\])?\s*\{)([^}]*?)\.eps\}`)

type epsUse struct {
	file string // project-relative .tex file
	line int    // from 1
	name string // as written, without .eps
	eps  string // the figure's full path, or "" if it isn't found
}

// epsUses lists the EPS figures the paper built from main includes.
func epsUses(root, main string) []epsUse {
	full := filepath.Join(filepath.Clean(root), filepath.FromSlash(main))
	dirs := append([]string{filepath.Dir(full)}, texSearchPaths(root, filepath.Dir(full))...)
	var out []epsUse
	for _, rel := range texClosure(root, main) {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		for i, line := range strings.Split(stripComments(string(b)), "\n") {
			for _, m := range includeEPS.FindAllStringSubmatch(line, -1) {
				u := epsUse{file: rel, line: i + 1, name: strings.TrimSpace(m[2])}
				u.eps = findInPaper(root, u.name+".eps", dirs...)
				out = append(out, u)
			}
		}
	}
	return out
}

func ghostscript() string {
	names := []string{"gs"}
	if runtime.GOOS == "windows" {
		names = []string{"gswin64c", "gswin32c", "gs"}
	}
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

// epsProblems points at each EPS figure. stopped says the build wrote no PDF because of them.
func epsProblems(root, main string, stopped bool) []TexProblem {
	level, what := "warning", "is left out of the PDF"
	if stopped {
		level, what = "error", "stopped the PDF"
	}
	how := "Convert it to PDF and include the .pdf."
	fix := ""
	if ghostscript() != "" {
		how, fix = "Convert to PDF writes a .pdf beside it with Ghostscript and includes that.", "eps"
	} else {
		how = "Install Ghostscript and the app can convert it, or save it as PDF from the program that drew it and include the .pdf."
	}
	var ps []TexProblem
	for _, u := range epsUses(root, main) {
		ps = append(ps, TexProblem{Level: level, File: u.file, Line: u.line, Fix: fix,
			Message: fmt.Sprintf("Tectonic can't read EPS figures: %s.eps %s. %s", u.name, what, how)})
	}
	if len(ps) == 0 {
		ps = append(ps, TexProblem{Level: level, Message: fmt.Sprintf("Tectonic can't read EPS figures, and one %s. Convert it to PDF and include the .pdf.", what)})
	}
	return ps
}

// EPSResult says what ConvertEPS did.
type EPSResult struct {
	Converted []string `json:"converted"` // the PDFs written, project-relative
	Edited    []string `json:"edited"`    // the .tex files whose \includegraphics now name the PDF
}

// ConvertEPS converts the EPS figures the paper built from main includes to PDF, beside each
// EPS file, and changes those \includegraphics to the PDF. A PDF already there is used as it
// is. The EPS files stay.
func (a *App) ConvertEPS(root, main string) (EPSResult, error) {
	if _, err := mainDir(root, main); err != nil {
		return EPSResult{}, err
	}
	return a.convertEPSAt(root, main)
}

func (a *App) convertEPSAt(root, main string) (EPSResult, error) {
	res := EPSResult{Converted: []string{}, Edited: []string{}}
	gs := ghostscript()
	if gs == "" {
		return res, errors.New("Ghostscript isn't installed. Install it, or convert the figures to PDF yourself")
	}
	uses := epsUses(root, main)
	if len(uses) == 0 {
		return res, errors.New("the paper includes no EPS figures")
	}
	byFile := map[string]map[int]bool{} // file → lines to change
	done := map[string]bool{}
	var missing []string
	for _, u := range uses {
		if u.eps == "" {
			missing = append(missing, u.name+".eps")
			continue
		}
		pdf := strings.TrimSuffix(u.eps, filepath.Ext(u.eps)) + ".pdf"
		if !done[u.eps] {
			done[u.eps] = true
			if _, err := os.Stat(pdf); err != nil {
				if err := epsToPDF(gs, u.eps, pdf); err != nil {
					return res, fmt.Errorf("couldn't convert %s: %w", relOf(root, u.eps), err)
				}
				res.Converted = append(res.Converted, relOf(root, pdf))
			}
		}
		if byFile[u.file] == nil {
			byFile[u.file] = map[int]bool{}
		}
		byFile[u.file][u.line] = true
	}
	for file, lines := range byFile {
		full := filepath.Join(root, filepath.FromSlash(file))
		b, err := os.ReadFile(full)
		if err != nil {
			return res, err
		}
		text := strings.Split(string(b), "\n")
		clean := strings.Split(stripComments(string(b)), "\n")
		for n := range lines {
			if n-1 >= len(text) || len(clean[n-1]) != len(text[n-1]) {
				continue
			}
			// Change only the uncommented includes, found on the cleaned line.
			line, c := text[n-1], clean[n-1]
			locs := includeEPS.FindAllStringSubmatchIndex(c, -1)
			for i := len(locs) - 1; i >= 0; i-- {
				end := locs[i][1]
				line = line[:end-5] + ".pdf}" + line[end:]
			}
			text[n-1] = line
		}
		if err := os.WriteFile(full, []byte(strings.Join(text, "\n")), 0o644); err != nil {
			return res, err
		}
		res.Edited = append(res.Edited, file)
	}
	if len(missing) > 0 {
		return res, fmt.Errorf("couldn't find %s", strings.Join(missing, ", "))
	}
	return res, nil
}

func epsToPDF(gs, eps, pdf string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	tmp := pdf + ".part"
	cmd := exec.CommandContext(ctx, gs, "-q", "-dNOPAUSE", "-dBATCH", "-dSAFER", "-dEPSCrop", "-sDEVICE=pdfwrite", "-sOutputFile="+tmp, eps)
	hideWindow(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("%v: %s", err, lastLines(string(out), 3))
	}
	return os.Rename(tmp, pdf)
}
