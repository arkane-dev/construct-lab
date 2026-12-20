package main

// SyncTeX: jump between a line of the source and its place in the PDF.
//
// Tectonic writes build/<name>.synctex.gz with --synctex. The format is text, one record per
// line: "Input:<tag>:<path>" names the files, "{n" and "}n" open and close page n, and inside
// a page "[" and "(" open vertical and horizontal boxes ("]" and ")" close them). Other
// records are single points: "h" and "v" empty boxes, "k" kerns, "g" glue, "$" maths, "r"
// rules, "x" current points. Each holds "tag,line:x,y" and, for boxes, ":width,height,depth".
// Positions are in TeX's scaled points from the page's top-left corner.

import (
	"bufio"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// One scaled point in PDF points: 65536 sp per TeX point, 72.27 TeX points per inch, 72 PDF points.
const spPerBP = 65536 * 72.27 / 72

type stNode struct {
	kind       byte // ( [ h v k g $ r x
	tag, line  int
	x, y       float64 // PDF points from the top-left
	w, h, d    float64
	parent     int // index of the enclosing box, -1 at the top of a page
	page       int
	hasExtents bool
}

type synctexData struct {
	inputs map[int]string // tag → absolute path ("" for files outside the project)
	nodes  []stNode
}

func parseSynctex(r io.Reader, buildDir string) (*synctexData, error) {
	sd := &synctexData{inputs: map[int]string{}}
	unit, mag := 1.0, 1.0
	var xoff, yoff float64
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	page := 0
	var stack []int
	content := false
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			continue
		}
		if !content {
			key, val, _ := strings.Cut(line, ":")
			switch key {
			case "Input":
				addInput(sd, val, buildDir)
			case "Unit":
				unit, _ = strconv.ParseFloat(val, 64)
			case "Magnification":
				if m, err := strconv.ParseFloat(val, 64); err == nil && m > 0 {
					mag = m / 1000
				}
			case "X Offset":
				xoff, _ = strconv.ParseFloat(val, 64)
			case "Y Offset":
				yoff, _ = strconv.ParseFloat(val, 64)
			case "Content":
				content = true
			}
			continue
		}
		if strings.HasPrefix(line, "Input:") {
			addInput(sd, strings.TrimPrefix(line, "Input:"), buildDir)
			continue
		}
		if strings.HasPrefix(line, "Postamble:") {
			break
		}
		c := line[0]
		switch c {
		case '{':
			page, _ = strconv.Atoi(line[1:])
			stack = stack[:0]
			continue
		case '}':
			stack = stack[:0]
			continue
		case ']', ')':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			continue
		case '[', '(', 'h', 'v', 'k', 'g', '$', 'r', 'x':
		default:
			continue // "!" byte counts and anything newer than this parser
		}
		n, ok := parseRecord(line[1:])
		if !ok || page == 0 {
			continue
		}
		n.kind = c
		n.page = page
		n.parent = -1
		if len(stack) > 0 {
			n.parent = stack[len(stack)-1]
		}
		scale := unit * mag / spPerBP
		n.x = n.x*scale + xoff/spPerBP
		n.y = n.y*scale + yoff/spPerBP
		n.w, n.h, n.d = n.w*scale, n.h*scale, n.d*scale
		sd.nodes = append(sd.nodes, n)
		if c == '[' || c == '(' {
			stack = append(stack, len(sd.nodes)-1)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if !content {
		return nil, errors.New("the SyncTeX file has no content")
	}
	return sd, nil
}

func addInput(sd *synctexData, val, buildDir string) {
	tagS, p, ok := strings.Cut(val, ":")
	if !ok {
		return
	}
	tag, err := strconv.Atoi(tagS)
	if err != nil {
		return
	}
	if p != "" && !filepath.IsAbs(p) {
		// Relative names are from where TeX ran: the paper folder, one up from build/.
		p = filepath.Join(filepath.Dir(buildDir), p)
	}
	if p != "" {
		p = filepath.Clean(p)
	}
	sd.inputs[tag] = p
}

// parseRecord reads "tag,line:x,y" and an optional ":w,h,d" (or ":w" for kerns).
func parseRecord(s string) (stNode, bool) {
	var n stNode
	parts := strings.Split(s, ":")
	if len(parts) < 2 {
		return n, false
	}
	tl := strings.SplitN(parts[0], ",", 2)
	xy := strings.SplitN(parts[1], ",", 2)
	if len(tl) != 2 || len(xy) != 2 {
		return n, false
	}
	var err error
	if n.tag, err = strconv.Atoi(tl[0]); err != nil {
		return n, false
	}
	if n.line, err = strconv.Atoi(tl[1]); err != nil {
		return n, false
	}
	x, err1 := strconv.ParseFloat(xy[0], 64)
	y, err2 := strconv.ParseFloat(xy[1], 64)
	if err1 != nil || err2 != nil {
		return n, false
	}
	n.x, n.y = x, y
	if len(parts) >= 3 {
		ext := strings.Split(parts[2], ",")
		if len(ext) == 3 {
			n.w, _ = strconv.ParseFloat(ext[0], 64)
			n.h, _ = strconv.ParseFloat(ext[1], 64)
			n.d, _ = strconv.ParseFloat(ext[2], 64)
			n.hasExtents = true
		} else if len(ext) == 1 {
			n.w, _ = strconv.ParseFloat(ext[0], 64)
		}
	}
	return n, true
}

// SyncBox is a place in the PDF, in PDF points from the page's top-left corner.
type SyncBox struct {
	Page int     `json:"page"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"` // the top of the box
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

// toPDF finds where a source line went. A line usually spans part of one or more typeset
// lines: each is returned as the box of the typeset line holding it, on the first page the
// line reaches. With no record for the line (a blank line, a comment), the next line that
// has one is used, then the previous.
func (sd *synctexData) toPDF(file string, line int) []SyncBox {
	tags := map[int]bool{}
	for t, p := range sd.inputs {
		if p != "" && samePath(p, file) {
			tags[t] = true
		}
	}
	if len(tags) == 0 {
		return nil
	}
	// Words leave point records (glue, kerns, maths). A box alone records where its paragraph
	// ended, often a blank line, so boxes are only used when there are no words.
	words, boxes := map[int][]int{}, map[int][]int{}
	maxLine := 0
	for i, n := range sd.nodes {
		if !tags[n.tag] {
			continue
		}
		if n.kind == '(' || n.kind == '[' {
			boxes[n.line] = append(boxes[n.line], i)
		} else {
			words[n.line] = append(words[n.line], i)
		}
		maxLine = max(maxLine, n.line)
	}
	var hits []int
	for _, m := range []map[int][]int{words, boxes} {
		for l := line; l <= maxLine && hits == nil; l++ {
			hits = m[l]
		}
		for l := line - 1; l > 0 && hits == nil; l-- {
			hits = m[l]
		}
		if hits != nil {
			break
		}
	}
	if hits == nil {
		return nil
	}
	page := sd.nodes[hits[0]].page
	for _, i := range hits {
		page = min(page, sd.nodes[i].page)
	}
	seen := map[int]bool{}
	var out []SyncBox
	for _, i := range hits {
		if sd.nodes[i].page != page {
			continue
		}
		b := sd.lineBox(i)
		if b < 0 || seen[b] {
			continue
		}
		seen[b] = true
		n := sd.nodes[b]
		out = append(out, SyncBox{Page: n.page, X: n.x, Y: n.y - n.h, W: n.w, H: n.h + n.d})
	}
	if out == nil {
		n := sd.nodes[hits[0]]
		out = []SyncBox{{Page: n.page, X: n.x, Y: n.y - 10, W: 0, H: 12}}
	}
	return out
}

// lineBox is the innermost horizontal box with a size that holds node i (or i itself). That's
// a typeset line for text, or the box of a figure or an equation.
func (sd *synctexData) lineBox(i int) int {
	for j := i; j >= 0; j = sd.nodes[j].parent {
		n := sd.nodes[j]
		if n.kind == '(' && n.w > 0 && n.h+n.d > 0 {
			return j
		}
	}
	return -1
}

// toSource finds the source line behind a point in the PDF: the smallest horizontal box
// holding the point (or the nearest one), then the record in it closest before the point.
// Words in a paragraph carry their own lines in the glue between them, while the box of a
// typeset line carries the line where the paragraph ended.
func (sd *synctexData) toSource(page int, x, y float64) (string, int, bool) {
	best, bestScore := -1, math.Inf(1)
	onPage := false
	for i, n := range sd.nodes {
		// Boxes with no height are skipped: page headers and footers are such boxes, and they
		// carry whichever file TeX was reading when the page went out.
		if n.page != page || n.kind != '(' || n.w <= 0 || n.h+n.d <= 0 || sd.inputs[n.tag] == "" {
			continue
		}
		top, bottom := n.y-n.h, n.y+n.d
		dy := math.Max(0, math.Max(top-y, y-bottom))
		dx := math.Max(0, math.Max(n.x-x, x-(n.x+n.w)))
		// A header, footer or page number isn't the source's: a point on one finds nothing,
		// and a point near one finds the nearest text instead.
		if sd.furniture(i) {
			if dx == 0 && dy == 0 {
				onPage = true
			}
			continue
		}
		// Inside: the smallest box wins. Outside: the nearest, mostly by height.
		score := dy*1e6 + dx*1e3
		if dx == 0 && dy == 0 {
			score = -1e12 + n.w*(n.h+n.d)
		}
		if score < bestScore {
			best, bestScore = i, score
		}
	}
	if best < 0 || onPage {
		return "", 0, false
	}
	// Each record sits where a word starts. Take the last one before the point; before the
	// first word, the first one. The box's own line is where its paragraph ended, so it's
	// only the fallback.
	pick, first := best, -1
	px, fx := -math.MaxFloat64, math.MaxFloat64
	for i := best + 1; i < len(sd.nodes); i++ {
		n := sd.nodes[i]
		if n.page != page {
			break
		}
		if !sd.inside(i, best) {
			// Records are in order, so the box's records end at the first one outside it.
			if n.parent < best {
				break
			}
			continue
		}
		if sd.inputs[n.tag] == "" {
			continue
		}
		if n.x < fx {
			first, fx = i, n.x
		}
		if n.x <= x+0.5 && n.x >= px {
			pick, px = i, n.x
		}
	}
	if pick == best && first >= 0 {
		pick = first
	}
	n := sd.nodes[pick]
	return sd.inputs[n.tag], n.line, true
}

// furniture says if box i is part of the page rather than the text: a header, a footer or a
// page number. TeX builds those when the page goes out, so the box and everything in it carry
// the page's own place, which is just whichever line TeX was reading then. Lines of text hold
// records from the lines their words came from.
func (sd *synctexData) furniture(i int) bool {
	top := i
	for sd.nodes[top].parent >= 0 {
		top = sd.nodes[top].parent
	}
	t := sd.nodes[top]
	same := func(n stNode) bool { return n.tag == t.tag && n.line == t.line }
	if top == i || !same(sd.nodes[i]) {
		return false
	}
	// Headers and footers sit beside the text block, a vertical box with the same parent that
	// takes up most of it. Lines of text sit inside that block.
	p := sd.nodes[i].parent
	ph := sd.nodes[p].h + sd.nodes[p].d
	beside := false
	for j := p + 1; j < len(sd.nodes) && sd.nodes[j].page == sd.nodes[i].page; j++ {
		n := sd.nodes[j]
		if n.parent == p && n.kind == '[' && n.h+n.d >= ph/2 {
			beside = true
			break
		}
	}
	if !beside {
		return false
	}
	for j := i + 1; j < len(sd.nodes) && sd.nodes[j].page == sd.nodes[i].page; j++ {
		if !sd.inside(j, i) {
			if sd.nodes[j].parent < i {
				break
			}
			continue
		}
		if !same(sd.nodes[j]) {
			return false
		}
	}
	return true
}

func (sd *synctexData) inside(i, box int) bool {
	for j := sd.nodes[i].parent; j >= 0; j = sd.nodes[j].parent {
		if j == box {
			return true
		}
	}
	return false
}

func samePath(a, b string) bool {
	if a == b {
		return true
	}
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	return err1 == nil && err2 == nil && ra == rb
}

// The parsed file is kept until it changes, so clicks don't parse it again.
var synctexCache struct {
	sync.Mutex
	path string
	mod  int64
	data *synctexData
}

func loadSynctex(root, main string) (*synctexData, error) {
	full, err := resolveIn(root, main)
	if err != nil {
		return nil, err
	}
	build := filepath.Join(filepath.Dir(full), "build")
	p := filepath.Join(build, strings.TrimSuffix(filepath.Base(full), filepath.Ext(full))+".synctex.gz")
	info, err := os.Stat(p)
	if err != nil {
		return nil, errors.New("there's no SyncTeX data yet. Build the paper first")
	}
	synctexCache.Lock()
	defer synctexCache.Unlock()
	if synctexCache.path == p && synctexCache.mod == info.ModTime().UnixNano() {
		return synctexCache.data, nil
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("the SyncTeX file can't be read: %w", err)
	}
	sd, err := parseSynctex(gz, build)
	if err != nil {
		return nil, err
	}
	synctexCache.path, synctexCache.mod, synctexCache.data = p, info.ModTime().UnixNano(), sd
	return sd, nil
}

// SyncToPDF finds where a line of a paper file is in the main file's PDF.
func (a *App) SyncToPDF(root, main, file string, line int) ([]SyncBox, error) {
	sd, err := loadSynctex(root, main)
	if err != nil {
		return nil, err
	}
	full, err := resolveIn(root, file)
	if err != nil {
		return nil, err
	}
	boxes := sd.toPDF(full, line)
	if boxes == nil {
		return []SyncBox{}, nil
	}
	return boxes, nil
}

// SyncSpot is a line in a project file.
type SyncSpot struct {
	File string `json:"file"` // project-relative
	Line int    `json:"line"`
}

// SyncToSource finds the line behind a point on a page of the main file's PDF.
func (a *App) SyncToSource(root, main string, page int, x, y float64) (SyncSpot, error) {
	sd, err := loadSynctex(root, main)
	if err != nil {
		return SyncSpot{}, err
	}
	file, line, ok := sd.toSource(page, x, y)
	if !ok {
		return SyncSpot{}, errors.New("nothing from the source is there")
	}
	rel, err := filepath.Rel(filepath.Clean(root), file)
	if err != nil || strings.HasPrefix(rel, "..") {
		return SyncSpot{}, errors.New("that part of the PDF comes from a file outside the project")
	}
	if b, err := os.ReadFile(file); err == nil {
		line = mathStart(strings.Split(string(b), "\n"), line)
	}
	return SyncSpot{File: filepath.ToSlash(rel), Line: line}, nil
}

var (
	mathEnd   = regexp.MustCompile(`^\s*(\\end\{(equation|align|gather|multline|flalign|alignat|eqnarray|displaymath|math)\*?\}|\\\]|\$\$)`)
	mathBegin = regexp.MustCompile(`\\begin\{(equation|align|gather|multline|flalign|alignat|eqnarray|displaymath|math)\*?\}|(?:^|[^\\])\\\[|\$\$`)
)

// mathStart moves a line that closes display maths to the first line of its body. TeX sets a
// display when it reaches the end, so every point in it reports the closing line. Lines count
// from 1.
func mathStart(lines []string, line int) int {
	if line < 1 || line > len(lines) || !mathEnd.MatchString(lines[line-1]) {
		return line
	}
	for i := line - 1; i >= 1 && i > line-200; i-- {
		text := lines[i-1]
		if c := strings.Index(text, "%"); c >= 0 {
			text = text[:c]
		}
		if i < line && mathEnd.MatchString(text) && !strings.Contains(text, "$$") {
			return line // another display closes first: not ours to guess
		}
		if loc := mathBegin.FindStringIndex(text); loc != nil {
			if strings.TrimSpace(text[loc[1]:]) != "" {
				return i // the body starts on the opening line
			}
			if i+1 < line {
				return i + 1
			}
			return i
		}
	}
	return line
}
