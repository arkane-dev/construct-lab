package main

// Citations in the paper and the library. A build first reads the \cite keys in paper/'s .tex
// files. A key the .bib files lack, but the library has, gets its entry appended to the .bib
// file. Entries already there are never rewritten, so hand edits stay. Keys neither has are
// reported with the library keys that look closest. Cited papers join the project's
// collection, so the library shows what the paper uses.

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// CiteUse is one place a key is cited. Col counts UTF-16 units from the line's start, as the
// editor does.
type CiteUse struct {
	Key     string           `json:"key"`
	File    string           `json:"file"` // project-relative
	Line    int              `json:"line"`
	Col     int              `json:"col"`
	Suggest []CiteSuggestion `json:"suggest"` // library papers with a similar key, best first
}

type CiteSuggestion struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Year  int    `json:"year"`
}

// Citations is what a build found and did about them.
type Citations struct {
	Bib     string    `json:"bib"`     // the .bib file new entries go to, project-relative
	Added   []string  `json:"added"`   // keys whose entries came from the library this build
	Unknown []CiteUse `json:"unknown"` // keys in neither the .bib files nor the library
	Library bool      `json:"library"` // false when the library couldn't be asked
}

// libPaper is the part of a library paper this file needs.
type libPaper struct {
	Key     string   `json:"key"`
	Title   string   `json:"title"`
	Authors []string `json:"authors"`
	Year    int      `json:"year"`
}

// libraryCall asks the Python service's library. Tests replace it.
var libraryCall = func(a *App, method, path, body string) (string, error) {
	return a.Call(method, path, body)
}

var (
	citeCmd  = regexp.MustCompile(`\\([A-Za-z]*cite[A-Za-z]*)\*?\s*(?:\[[^\]]*\]\s*){0,2}\{([^}]*)\}`)
	bibCmd   = regexp.MustCompile(`\\bibliography\s*\{([^}]*)\}`)
	bibRes   = regexp.MustCompile(`\\addbibresource\s*(?:\[[^\]]*\]\s*)?\{([^}]*)\}`)
	bibEntry = regexp.MustCompile(`@\s*([A-Za-z]+)\s*[{(]\s*([^,\s{}()]+)\s*,`)
)

// Commands with "cite" in the name whose argument isn't a key.
var notCite = map[string]bool{"citestyle": true, "citeindextrue": true, "citeindexfalse": true}

// stripComments blanks out TeX comments, keeping every offset and newline in place.
func stripComments(s string) string {
	b := []byte(s)
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++ // an escaped character, \% included
		case '%':
			for ; i < len(b) && b[i] != '\n'; i++ {
				b[i] = ' '
			}
		}
	}
	return string(b)
}

// citesIn finds every cited key in one file's text, in order.
var verbatimEnv = regexp.MustCompile(`\\begin\{(verbatim\*?|lstlisting|minted|Verbatim)\}`)

// blankVerbatim turns the text of \verb and verbatim environments into spaces, keeping every
// offset and line break, so a \cite shown as an example isn't read as one. Templates do this.
func blankVerbatim(s string) string {
	b := []byte(s)
	blank := func(from, to int) {
		for i := from; i < to && i < len(b); i++ {
			if b[i] != '\n' {
				b[i] = ' '
			}
		}
	}
	for i := 0; i < len(b); i++ {
		if b[i] != '\\' {
			continue
		}
		if strings.HasPrefix(s[i:], `\verb`) && i+5 < len(b) && !isLetter(b[i+5]) {
			j := i + 5
			if b[j] == '*' {
				j++
			}
			if j >= len(b) || b[j] == '\n' {
				continue
			}
			d := b[j]
			end := strings.IndexByte(s[j+1:], d)
			nl := strings.IndexByte(s[j+1:], '\n')
			if end < 0 || (nl >= 0 && nl < end) {
				continue
			}
			blank(j+1, j+1+end)
			i = j + 1 + end
			continue
		}
		if m := verbatimEnv.FindStringSubmatchIndex(s[i:]); m != nil && m[0] == 0 {
			closing := `\end{` + s[i+m[2]:i+m[3]] + `}`
			start := i + m[1]
			end := strings.Index(s[start:], closing)
			if end < 0 {
				end = len(s) - start
			}
			blank(start, start+end)
			i = start + end
		} else {
			i++ // the escaped character
		}
	}
	return string(b)
}

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func citesIn(text, file string) []CiteUse {
	var out []CiteUse
	clean := blankVerbatim(stripComments(text))
	if i := strings.Index(clean, `\end{document}`); i >= 0 {
		clean = clean[:i] // TeX reads nothing after it
	}
	lineStarts := []int{0}
	for i, c := range clean {
		if c == '\n' {
			lineStarts = append(lineStarts, i+1)
		}
	}
	for _, m := range citeCmd.FindAllStringSubmatchIndex(clean, -1) {
		if notCite[clean[m[2]:m[3]]] {
			continue
		}
		start := m[4]
		for _, part := range strings.SplitAfter(clean[m[4]:m[5]], ",") {
			key := strings.TrimSpace(strings.TrimSuffix(part, ","))
			if key != "" && key != "*" {
				at := start + strings.Index(part, key)
				ln := sort.SearchInts(lineStarts, at+1) - 1
				col := len(utf16.Encode([]rune(text[lineStarts[ln]:at])))
				out = append(out, CiteUse{Key: key, File: file, Line: ln + 1, Col: col})
			}
			start += len(part)
		}
	}
	return out
}

// bibKeys lists the entry keys in a .bib file.
func bibKeys(text string) map[string]bool {
	keys := map[string]bool{}
	for _, m := range bibEntry.FindAllStringSubmatch(text, -1) {
		switch strings.ToLower(m[1]) {
		case "string", "comment", "preamble":
		default:
			keys[m[2]] = true
		}
	}
	return keys
}

// bibFilesIn lists the .bib files a document names, relative to paper/, in order.
func bibFilesIn(text string) []string {
	var out []string
	clean := stripComments(text)
	for _, m := range bibCmd.FindAllStringSubmatch(clean, -1) {
		for _, n := range strings.Split(m[1], ",") {
			if n = strings.TrimSpace(n); n != "" {
				if !strings.HasSuffix(strings.ToLower(n), ".bib") {
					n += ".bib"
				}
				out = append(out, n)
			}
		}
	}
	for _, m := range bibRes.FindAllStringSubmatch(clean, -1) {
		if n := strings.TrimSpace(m[1]); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// findInPaper looks for name in dirs in turn, as TeX does with the main file's folder and the
// search path. The first that exists wins. It returns "" if there's none, or if the name leads
// out of paper/.
func findInPaper(root, name string, dirs ...string) string {
	paper := filepath.Join(filepath.Clean(root), "paper")
	seen := map[string]bool{}
	for _, d := range dirs {
		if seen[d] {
			continue
		}
		seen[d] = true
		r, err := filepath.Rel(paper, filepath.Join(d, filepath.FromSlash(name)))
		if err != nil {
			continue
		}
		full, err := within(paper, r)
		if err != nil {
			continue
		}
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			return full
		}
	}
	return ""
}

// paperTexFiles lists the .tex files under paper/, build/ aside, as project-relative paths.
func paperTexFiles(root string) []string {
	var out []string
	dir := filepath.Join(filepath.Clean(root), "paper")
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && (p == filepath.Join(dir, "build") || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".tex") {
			out = append(out, relOf(root, p))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

var texInput = regexp.MustCompile(`\\(?:input|include|subfile)\s*\{([^}]+)\}`)

// texClosure is main and every .tex file it pulls in through \input, \include or \subfile,
// in turn: the files one build reads. Paths are project-relative with forward slashes.
// Another paper in the same folder isn't part of it.
func texClosure(root, main string) []string {
	paper := filepath.Join(root, "paper")
	mainAt := filepath.Dir(filepath.Join(root, filepath.FromSlash(main)))
	seen := map[string]bool{}
	var out []string
	var walk func(rel string)
	walk = func(rel string) {
		if seen[rel] || len(out) > 500 {
			return
		}
		seen[rel] = true
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			return
		}
		out = append(out, rel)
		dir := filepath.Dir(filepath.Join(root, filepath.FromSlash(rel)))
		for _, m := range texInput.FindAllStringSubmatch(stripComments(string(b)), -1) {
			name := strings.TrimSpace(m[1])
			if filepath.Ext(name) == "" {
				name += ".tex"
			}
			if full := findInPaper(root, name, dir, mainAt, paper); full != "" && strings.EqualFold(filepath.Ext(full), ".tex") {
				walk(relOf(root, full))
			}
		}
	}
	walk(filepath.ToSlash(main))
	sort.Strings(out)
	return out
}

// checkCitations reads the citations of the paper built from main, and brings missing entries
// in from the library. With main "", it reads every .tex file in paper/. It writes to the .bib
// file and the project's collection, and changes nothing else.
func (a *App) checkCitations(root, main string) Citations {
	root = filepath.Clean(root)
	dir := filepath.Join(root, "paper")
	var uses []CiteUse
	var bibs []string
	files := paperTexFiles(root)
	if main != "" {
		files = texClosure(root, main)
	}
	for _, rel := range files {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			continue
		}
		uses = append(uses, citesIn(string(b), rel)...)
		bibs = append(bibs, bibFilesIn(string(b))...)
	}
	if len(bibs) == 0 {
		bibs = []string{"refs.bib"}
	}
	res := Citations{Added: []string{}, Unknown: []CiteUse{}}
	have := map[string]bool{}
	target := ""
	// A .bib file is found next to the main file first, then at the top of paper/. One that
	// isn't there yet goes at the top, where every template can use it.
	at := dir
	if main != "" {
		at = filepath.Dir(filepath.Join(root, filepath.FromSlash(main)))
	}
	for _, b := range bibs {
		full := findInPaper(root, b, at, dir)
		if full == "" {
			var err error
			if full, err = within(dir, b); err != nil {
				continue
			}
		}
		if target == "" {
			target = full
		}
		if text, err := os.ReadFile(full); err == nil {
			for k := range bibKeys(string(text)) {
				have[k] = true
			}
		}
	}
	if target == "" || len(uses) == 0 {
		return res
	}
	res.Bib = relOf(root, target)

	var lib []libPaper
	inLib := map[string]libPaper{}
	if s, err := libraryCall(a, "GET", "/library/papers", ""); err == nil && json.Unmarshal([]byte(s), &lib) == nil {
		res.Library = true
		for _, p := range lib {
			inLib[p.Key] = p
		}
	}

	// Keys to bring in, once each, in the order they're first cited.
	var fetch, cited []string
	seen := map[string]bool{}
	for _, u := range uses {
		if seen[u.Key] {
			continue
		}
		seen[u.Key] = true
		if _, ok := inLib[u.Key]; ok {
			cited = append(cited, u.Key)
			if !have[u.Key] {
				fetch = append(fetch, u.Key)
			}
		}
	}
	if len(fetch) > 0 {
		if text, err := libraryCall(a, "GET", "/library/export/bibtex?keys="+url.QueryEscape(strings.Join(fetch, ",")), ""); err == nil && strings.TrimSpace(text) != "" {
			if appendBib(target, text) == nil {
				for k := range bibKeys(text) {
					have[k] = true
				}
				for _, k := range fetch {
					if have[k] {
						res.Added = append(res.Added, k)
					}
				}
			}
		}
	}
	if len(cited) > 0 {
		if p, err := readProject(root); err == nil && p.Meta.ID != "" {
			body, _ := json.Marshal(map[string][]string{"keys": cited})
			libraryCall(a, "POST", "/library/collections/"+url.PathEscape(p.Meta.ID)+"/add", string(body))
		}
	}
	for _, u := range uses {
		if !have[u.Key] {
			u.Suggest = suggestKeys(u.Key, lib)
			res.Unknown = append(res.Unknown, u)
		}
	}
	return res
}

// appendBib adds entries to the end of a .bib file, making it if need be.
func appendBib(path, entries string) error {
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	text := string(old)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	if strings.TrimSpace(text) != "" {
		text += "\n"
	}
	return os.WriteFile(path, []byte(text+strings.TrimSpace(entries)+"\n"), 0o644)
}

// suggestKeys ranks library papers by how close their key is to an unknown one. A key that
// starts with the first author's family name, or holds the year, counts as closer.
func suggestKeys(key string, lib []libPaper) []CiteSuggestion {
	type scored struct {
		p libPaper
		s float64
	}
	k := strings.ToLower(key)
	var all []scored
	for _, p := range lib {
		pk := strings.ToLower(p.Key)
		n := max(len([]rune(k)), len([]rune(pk)))
		if n == 0 {
			continue
		}
		s := 1 - float64(editDistance(k, pk))/float64(n)
		if len(p.Authors) > 0 {
			family := strings.ToLower(strings.TrimSpace(strings.SplitN(p.Authors[0], ",", 2)[0]))
			if len(family) > 2 && strings.HasPrefix(k, family) {
				s += 0.2
			}
		}
		if p.Year > 0 && strings.Contains(k, strconv.Itoa(p.Year)) {
			s += 0.1
		}
		if pk == k {
			s += 1 // only the case differs
		}
		if s >= 0.5 {
			all = append(all, scored{p, s})
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].s > all[j].s })
	out := []CiteSuggestion{}
	for i := 0; i < len(all) && i < 3; i++ {
		out = append(out, CiteSuggestion{Key: all[i].p.Key, Title: all[i].p.Title, Year: all[i].p.Year})
	}
	return out
}

// editDistance is the Levenshtein distance between two strings, by runes.
func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			c := 1
			if ra[i-1] == rb[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// dropCovered removes TeX's and BibTeX's own messages about keys the citation check reports.
func dropCovered(ps []TexProblem, unknown []CiteUse) []TexProblem {
	if len(unknown) == 0 {
		return ps
	}
	var marks []string
	for _, u := range unknown {
		marks = append(marks, "`"+u.Key+"'", `"`+u.Key+`"`, "'"+u.Key+"'") // LaTeX, BibTeX, biblatex
	}
	out := []TexProblem{}
	for _, p := range ps {
		covered := false
		if p.Level == "warning" {
			for _, m := range marks {
				if strings.Contains(p.Message, m) {
					covered = true
					break
				}
			}
		}
		if !covered {
			out = append(out, p)
		}
	}
	return out
}

// BibKeys lists the keys in the .bib files the paper names, for \cite completion. Entries
// written by hand are there, not in the library.
func (a *App) BibKeys(root string) ([]string, error) {
	if _, err := readProject(root); err != nil {
		return nil, err
	}
	dir := filepath.Join(filepath.Clean(root), "paper")
	// Each .bib file is looked for next to the file that names it, then at the top of paper/.
	var bibs []string
	for _, rel := range paperTexFiles(root) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if b, err := os.ReadFile(full); err == nil {
			for _, n := range bibFilesIn(string(b)) {
				if p := findInPaper(root, n, filepath.Dir(full), dir); p != "" {
					bibs = append(bibs, p)
				}
			}
		}
	}
	if len(bibs) == 0 {
		bibs = []string{filepath.Join(dir, "refs.bib")}
	}
	keys := map[string]bool{}
	for _, full := range bibs {
		if text, err := os.ReadFile(full); err == nil {
			for k := range bibKeys(string(text)) {
				keys[k] = true
			}
		}
	}
	out := make([]string, 0, len(keys))
	for k := range keys {
		out = append(out, k)
	}
	sort.Strings(out)
	return out, nil
}
