package tracking

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// MLflow's search language: clauses joined by AND, such as
//
//	metrics.acc > 0.9 and params.lr = '0.01' and tags.`mlflow.runName` LIKE 'base%'
//	attributes.status = 'FINISHED' and run_id IN ('a1', 'b2')
//
// Runs are filtered and sorted in Go: a research project holds hundreds or thousands of runs,
// not millions, and one code path is easier to keep identical to MLflow's.

type clause struct {
	kind  string // metric, param, tag, attribute, dataset
	key   string
	op    string // = != < <= > >= LIKE ILIKE IN NOT IN IS NULL IS NOT NULL
	str   string
	num   float64
	list  []string
	isNum bool
}

type token struct {
	kind string // ident, string, number, op, comma, lparen, rparen
	text string
}

func tokenize(s string) ([]token, error) {
	var out []token
	r := []rune(s)
	for i := 0; i < len(r); {
		c := r[i]
		switch {
		case unicode.IsSpace(c):
			i++
		case c == '\'' || c == '"' || c == '`':
			j := i + 1
			var b strings.Builder
			for ; j < len(r); j++ {
				if r[j] == c {
					if c == '\'' && j+1 < len(r) && r[j+1] == '\'' { // '' escapes a quote
						b.WriteRune(c)
						j++
						continue
					}
					break
				}
				b.WriteRune(r[j])
			}
			if j >= len(r) {
				return nil, invalid("Invalid filter: unterminated quote in '%s'", s)
			}
			kind := "string"
			if c != '\'' {
				kind = "quoted" // a quoted identifier part, or a string: the parser decides
			}
			out = append(out, token{kind, b.String()})
			i = j + 1
		case c == '(':
			out = append(out, token{"lparen", "("})
			i++
		case c == ')':
			out = append(out, token{"rparen", ")"})
			i++
		case c == ',':
			out = append(out, token{"comma", ","})
			i++
		case strings.ContainsRune("<>=!", c):
			j := i + 1
			if j < len(r) && r[j] == '=' {
				j++
			}
			op := string(r[i:j])
			if op == "!" {
				return nil, invalid("Invalid filter: '!' must be '!='")
			}
			out = append(out, token{"op", op})
			i = j
		default:
			j := i
			for j < len(r) && !unicode.IsSpace(r[j]) && !strings.ContainsRune("<>=!(),'\"", r[j]) {
				if r[j] == '`' {
					break
				}
				j++
			}
			word := string(r[i:j])
			// An identifier can continue with a quoted part: tags.`mlflow.runName` or metrics."my acc".
			for j < len(r) && (r[j] == '`' || r[j] == '"') && strings.HasSuffix(word, ".") {
				q := r[j]
				k := j + 1
				for k < len(r) && r[k] != q {
					k++
				}
				if k >= len(r) {
					return nil, invalid("Invalid filter: unterminated quote in '%s'", s)
				}
				word += string(r[j+1 : k])
				j = k + 1
			}
			if _, err := strconv.ParseFloat(word, 64); err == nil {
				out = append(out, token{"number", word})
			} else {
				out = append(out, token{"ident", word})
			}
			i = j
		}
	}
	return out, nil
}

var (
	runAttrs        = map[string]bool{"artifact_uri": true, "end_time": true, "run_id": true, "run_name": true, "start_time": true, "status": true, "user_id": true}
	runNumericAttrs = map[string]bool{"start_time": true, "end_time": true}
	attrAliases     = map[string]string{"created": "start_time", "Created": "start_time", "run name": "run_name", "Run name": "run_name", "Run Name": "run_name"}
	expAttrs        = map[string]bool{"name": true, "experiment_id": true, "creation_time": true, "last_update_time": true}
	expNumericAttrs = map[string]bool{"creation_time": true, "last_update_time": true}
	datasetKeys     = map[string]bool{"name": true, "digest": true, "context": true}
)

type target int

const (
	targetExperiments target = iota
	targetRuns
	targetModels
)

func entity(ident string, t target) (kind, key string, err error) {
	forRuns := t == targetRuns
	prefix, rest, dotted := strings.Cut(ident, ".")
	if dotted {
		switch strings.ToLower(prefix) {
		case "metric", "metrics":
			kind = "metric"
		case "param", "params", "parameter", "parameters":
			kind = "param"
		case "tag", "tags":
			kind = "tag"
		case "attribute", "attributes", "attr", "run":
			kind = "attribute"
		case "dataset", "datasets":
			if !forRuns {
				return "", "", invalid("Invalid attribute key '%s' specified. Valid keys are '%v'", ident, keys(expAttrs))
			}
			if !datasetKeys[rest] {
				return "", "", invalid("Invalid dataset key '%s' specified. Valid keys are '%v'", rest, keys(datasetKeys))
			}
			return "dataset", rest, nil
		default:
			dotted = false
		}
	}
	if !dotted {
		kind, rest = "attribute", ident
	}
	if (kind == "metric" || kind == "param") && t == targetExperiments {
		return "", "", invalid("Invalid attribute key '%s' specified. Valid keys are '%v'", ident, keys(expAttrs))
	}
	if kind == "attribute" {
		if a, ok := attrAliases[rest]; ok && forRuns {
			rest = a
		}
		valid := map[target]map[string]bool{targetRuns: runAttrs, targetExperiments: expAttrs, targetModels: modelAttrs}[t]
		if !valid[rest] {
			return "", "", invalid("Invalid attribute key '%s' specified. Valid keys are '%v'", rest, keys(valid))
		}
	}
	return kind, rest, nil
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var andRe = regexp.MustCompile(`(?i)^and$`)

func parseFilter(filter string, forRuns bool) ([]clause, error) {
	if forRuns {
		return parseFilterFor(filter, targetRuns)
	}
	return parseFilterFor(filter, targetExperiments)
}

func parseFilterFor(filter string, t target) ([]clause, error) {
	forRuns := t == targetRuns
	if strings.TrimSpace(filter) == "" {
		return nil, nil
	}
	toks, err := tokenize(filter)
	if err != nil {
		return nil, err
	}
	var out []clause
	for i := 0; i < len(toks); {
		if len(out) > 0 {
			if toks[i].kind != "ident" || !andRe.MatchString(toks[i].text) {
				return nil, invalid("Invalid filter '%s'. Only the 'AND' operator is supported.", filter)
			}
			i++
		}
		if i >= len(toks) || (toks[i].kind != "ident" && toks[i].kind != "quoted") {
			return nil, invalid("Invalid filter '%s'. Expected an identifier.", filter)
		}
		kind, key, err := entity(toks[i].text, t)
		if err != nil {
			return nil, err
		}
		c := clause{kind: kind, key: key}
		i++
		// The operator: a symbol, or LIKE, ILIKE, IN, NOT IN, IS NULL, IS NOT NULL.
		if i >= len(toks) {
			return nil, invalid("Invalid filter '%s'. Missing comparator.", filter)
		}
		switch t := toks[i]; {
		case t.kind == "op":
			c.op = t.text
			i++
		case t.kind == "ident":
			w := strings.ToUpper(t.text)
			switch {
			case w == "LIKE" || w == "ILIKE" || w == "IN":
				c.op = w
				i++
			case w == "NOT" && i+1 < len(toks) && strings.ToUpper(toks[i+1].text) == "IN":
				c.op = "NOT IN"
				i += 2
			case w == "IS" && i+1 < len(toks) && strings.ToUpper(toks[i+1].text) == "NULL":
				c.op = "IS NULL"
				i += 2
			case w == "IS" && i+2 < len(toks) && strings.ToUpper(toks[i+1].text) == "NOT" && strings.ToUpper(toks[i+2].text) == "NULL":
				c.op = "IS NOT NULL"
				i += 3
			default:
				return nil, invalid("Invalid comparator '%s' in filter '%s'.", t.text, filter)
			}
		default:
			return nil, invalid("Invalid comparator '%s' in filter '%s'.", t.text, filter)
		}
		numericAttrs := map[target]map[string]bool{targetRuns: runNumericAttrs, targetExperiments: expNumericAttrs, targetModels: modelNumericAttrs}[t]
		numeric := kind == "metric" || kind == "attribute" && numericAttrs[key]
		if err := checkOp(c, numeric, forRuns); err != nil {
			return nil, err
		}
		switch c.op {
		case "IS NULL", "IS NOT NULL":
		case "IN", "NOT IN":
			if i >= len(toks) || toks[i].kind != "lparen" {
				return nil, invalid("While parsing a list in the query, expected a non-empty list of string values, but got '%s'", filter)
			}
			i++
			for i < len(toks) && toks[i].kind != "rparen" {
				if toks[i].kind != "string" && toks[i].kind != "quoted" {
					return nil, invalid("While parsing a list in the query, expected string value, punctuation, or whitespace, but got different type in list: %s", toks[i].text)
				}
				c.list = append(c.list, toks[i].text)
				i++
				if i < len(toks) && toks[i].kind == "comma" {
					i++
				}
			}
			if i >= len(toks) || len(c.list) == 0 {
				return nil, invalid("While parsing a list in the query, expected a non-empty list of string values, but got '%s'", filter)
			}
			i++
		default:
			if i >= len(toks) {
				return nil, invalid("Invalid filter '%s'. Missing value.", filter)
			}
			v := toks[i]
			i++
			if numeric {
				if v.kind != "number" {
					return nil, invalid("Expected numeric value type for metric or numeric attribute. Found %s", v.text)
				}
				c.num, _ = strconv.ParseFloat(v.text, 64)
				c.isNum = true
			} else {
				if v.kind != "string" && v.kind != "quoted" {
					return nil, invalid("Value must be enclosed in single or double quotes: %s", v.text)
				}
				c.str = v.text
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func checkOp(c clause, numeric, forRuns bool) error {
	ok := map[string]bool{}
	switch {
	case c.kind == "metric" || numeric:
		ok = map[string]bool{">": true, ">=": true, "!=": true, "=": true, "<": true, "<=": true}
	case c.kind == "dataset":
		ok = map[string]bool{"!=": true, "=": true, "LIKE": true, "ILIKE": true, "IN": true, "NOT IN": true}
	case c.kind == "param" || c.kind == "tag":
		ok = map[string]bool{"!=": true, "=": true, "LIKE": true, "ILIKE": true, "IS NULL": true, "IS NOT NULL": true}
	default:
		ok = map[string]bool{"!=": true, "=": true, "LIKE": true, "ILIKE": true}
		if forRuns && c.key == "run_id" || c.key == "status" {
			ok["IN"], ok["NOT IN"] = true, true
		}
	}
	if !ok[c.op] {
		return invalid("Invalid comparator '%s' not one of '%v'", c.op, keys(ok))
	}
	return nil
}

// like is SQL LIKE: % is any run of characters, _ is one.
func like(s, pattern string, fold bool) bool {
	if fold {
		s, pattern = strings.ToLower(s), strings.ToLower(pattern)
	}
	var re strings.Builder
	re.WriteString("(?s)^")
	for _, r := range pattern {
		switch r {
		case '%':
			re.WriteString(".*")
		case '_':
			re.WriteString(".")
		default:
			re.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	re.WriteString("$")
	m, _ := regexp.MatchString(re.String(), s)
	return m
}

func compareNum(a float64, op string, b float64) bool {
	switch op {
	case "=":
		return a == b
	case "!=":
		return a != b
	case "<":
		return a < b
	case "<=":
		return a <= b
	case ">":
		return a > b
	case ">=":
		return a >= b
	}
	return false
}

func compareStr(a string, c clause) bool {
	switch c.op {
	case "=":
		return a == c.str
	case "!=":
		return a != c.str
	case "LIKE":
		return like(a, c.str, false)
	case "ILIKE":
		return like(a, c.str, true)
	case "IN":
		for _, v := range c.list {
			if a == v {
				return true
			}
		}
		return false
	case "NOT IN":
		for _, v := range c.list {
			if a == v {
				return false
			}
		}
		return true
	}
	return false
}

// view is what search sees of a run: its info, latest metrics, params and tags.
type view struct {
	run      *Run // nil for a logged model, which uses strAttrs and numAttrs
	strAttrs map[string]string
	numAttrs map[string]float64
	datasets []map[string]string // name, digest, context of each input
	metrics  map[string]float64
	params   map[string]string
	tags     map[string]string
}

func newView(r *Run) view {
	v := view{run: r, metrics: map[string]float64{}, params: map[string]string{}, tags: map[string]string{}}
	for _, in := range r.Inputs.DatasetInputs {
		d := map[string]string{"name": in.Dataset.Name, "digest": in.Dataset.Digest}
		for _, t := range in.Tags {
			if t.Key == datasetContextTag {
				d["context"] = t.Value
			}
		}
		v.datasets = append(v.datasets, d)
	}
	for _, m := range r.Data.Metrics {
		v.metrics[m.Key] = float64(m.Value)
	}
	for _, p := range r.Data.Params {
		v.params[p.Key] = p.Value
	}
	for _, t := range r.Data.Tags {
		v.tags[t.Key] = t.Value
	}
	return v
}

func (v view) attr(key string) (string, float64, bool) {
	if v.run == nil {
		if n, ok := v.numAttrs[key]; ok {
			return "", n, true
		}
		str, ok := v.strAttrs[key]
		return str, 0, ok
	}
	i := v.run.Info
	switch key {
	case "run_id":
		return i.RunID, 0, true
	case "run_name":
		return i.RunName, 0, true
	case "status":
		return i.Status, 0, true
	case "user_id":
		return i.UserID, 0, true
	case "artifact_uri":
		return i.ArtifactURI, 0, true
	case "start_time":
		return "", float64(i.StartTime), true
	case "end_time":
		if i.EndTime == nil {
			return "", 0, false
		}
		return "", float64(*i.EndTime), true
	}
	return "", 0, false
}

func (v view) matches(cs []clause) bool {
	for _, c := range cs {
		var ok bool
		switch c.kind {
		case "metric":
			m, has := v.metrics[c.key]
			ok = has && compareNum(m, c.op, c.num)
		case "param", "tag":
			src := v.params
			if c.kind == "tag" {
				src = v.tags
			}
			s, has := src[c.key]
			switch c.op {
			case "IS NULL":
				ok = !has
			case "IS NOT NULL":
				ok = has
			default:
				ok = has && compareStr(s, c)
			}
		case "dataset":
			// Any of the run's inputs will do.
			for _, d := range v.datasets {
				if s, has := d[c.key]; has && compareStr(s, c) {
					ok = true
					break
				}
			}
		case "attribute":
			s, n, has := v.attr(c.key)
			if c.isNum {
				ok = has && compareNum(n, c.op, c.num)
			} else {
				ok = has && compareStr(s, c)
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

type order struct {
	kind, key string
	desc      bool
}

var orderRe = regexp.MustCompile(`(?i)^(.*?)(?:\s+(ASC|DESC))?$`)

func parseOrder(list []string, forRuns bool) ([]order, error) {
	var out []order
	for _, s := range list {
		m := orderRe.FindStringSubmatch(strings.TrimSpace(s))
		ident := strings.TrimSpace(m[1])
		if ident == "" {
			return nil, invalid("Invalid order_by clause '%s'.", s)
		}
		toks, err := tokenize(ident)
		if err != nil || len(toks) != 1 || (toks[0].kind != "ident" && toks[0].kind != "quoted") {
			return nil, invalid("Invalid order_by clause '%s'. Could not be parsed.", s)
		}
		t := targetExperiments
		if forRuns {
			t = targetRuns
		}
		kind, key, err := entity(toks[0].text, t)
		if err != nil {
			return nil, err
		}
		out = append(out, order{kind, key, strings.EqualFold(m[2], "DESC")})
	}
	return out, nil
}

// sortKey is one run's value for one order clause. Missing values sort last, NaN just before them.
type sortKey struct {
	missing, nan bool
	num          float64
	str          string
	isNum        bool
}

func (v view) key(o order) sortKey {
	switch o.kind {
	case "metric":
		m, ok := v.metrics[o.key]
		if !ok {
			return sortKey{missing: true}
		}
		return sortKey{nan: math.IsNaN(m), num: m, isNum: true}
	case "param", "tag":
		src := v.params
		if o.kind == "tag" {
			src = v.tags
		}
		s, ok := src[o.key]
		return sortKey{missing: !ok, str: s}
	}
	s, n, ok := v.attr(o.key)
	isNum := runNumericAttrs[o.key]
	if v.run == nil {
		isNum = modelNumericAttrs[o.key]
	}
	return sortKey{missing: !ok, str: s, num: n, isNum: isNum}
}

// less says whether a sorts before b; equal reports a tie.
func (a sortKey) less(b sortKey, desc bool) (less, equal bool) {
	rank := func(k sortKey) int {
		switch {
		case k.missing:
			return 2
		case k.nan:
			return 1
		}
		return 0
	}
	if ra, rb := rank(a), rank(b); ra != rb || ra != 0 {
		return ra < rb, ra == rb
	}
	if a.isNum {
		if a.num == b.num {
			return false, true
		}
		return (a.num < b.num) != desc, false
	}
	if a.str == b.str {
		return false, true
	}
	return (a.str < b.str) != desc, false
}

type pageToken struct {
	Offset int `json:"offset"`
}

func decodeToken(t string) (int, error) {
	if t == "" {
		return 0, nil
	}
	b, err := base64.StdEncoding.DecodeString(t)
	var p pageToken
	if err == nil {
		err = json.Unmarshal(b, &p)
	}
	if err != nil || p.Offset < 0 {
		return 0, invalid("Invalid page token, could not base64-decode")
	}
	return p.Offset, nil
}

func encodeToken(offset int) string {
	b, _ := json.Marshal(pageToken{offset})
	return base64.StdEncoding.EncodeToString(b)
}

func viewTypeStages(viewType string) []string {
	switch viewType {
	case "DELETED_ONLY", "2":
		return []string{stageDeleted}
	case "ALL", "3":
		return []string{stageActive, stageDeleted}
	}
	return []string{stageActive}
}

func page[T any](items []T, token string, max int) ([]T, string, error) {
	if max <= 0 {
		max = defaultMaxResults
	}
	if max > maxSearchResults {
		return nil, "", invalid("Invalid value %d for parameter 'max_results' supplied. It must be at most %d", max, maxSearchResults)
	}
	off, err := decodeToken(token)
	if err != nil {
		return nil, "", err
	}
	if off >= len(items) {
		return []T{}, "", nil
	}
	end := off + max
	next := ""
	if end < len(items) {
		next = encodeToken(end)
	} else {
		end = len(items)
	}
	return items[off:end], next, nil
}

// SearchRuns filters, sorts and pages runs, as MLflow's runs/search does.
func (s *Store) SearchRuns(experimentIDs []string, filter, viewType string, maxResults int, orderBy []string, pageToken string) ([]Run, string, error) {
	cs, err := parseFilter(filter, true)
	if err != nil {
		return nil, "", err
	}
	ords, err := parseOrder(orderBy, true)
	if err != nil {
		return nil, "", err
	}
	if maxResults > maxSearchResults {
		return nil, "", invalid("Invalid value %d for parameter 'max_results' supplied. It must be at most %d", maxResults, maxSearchResults)
	}
	stages := map[string]bool{}
	for _, st := range viewTypeStages(viewType) {
		stages[st] = true
	}
	var views []view
	for _, eid := range experimentIDs {
		if _, err := strconv.ParseInt(eid, 10, 64); err != nil {
			continue
		}
		rows, err := s.db.Query(`SELECT run_uuid, lifecycle_stage FROM runs WHERE experiment_id = ?`, eid)
		if err != nil {
			return nil, "", err
		}
		var ids []string
		for rows.Next() {
			var id, stage string
			rows.Scan(&id, &stage)
			if stages[stage] {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			r, err := s.GetRun(id)
			if err != nil {
				return nil, "", err
			}
			if v := newView(r); v.matches(cs) {
				views = append(views, v)
			}
		}
	}
	// The caller's order, then newest first, then run id: MLflow's tie-breakers.
	ords = append(ords, order{"attribute", "start_time", true}, order{"attribute", "run_id", false})
	sort.SliceStable(views, func(i, j int) bool {
		for _, o := range ords {
			less, equal := views[i].key(o).less(views[j].key(o), o.desc)
			if !equal {
				return less
			}
		}
		return false
	})
	runs := make([]Run, len(views))
	for i, v := range views {
		runs[i] = *v.run
	}
	return page(runs, pageToken, maxResults)
}

// SearchExperiments filters by name and tags, and sorts by name, id or time.
func (s *Store) SearchExperiments(filter, viewType string, maxResults int, orderBy []string, pageToken string) ([]Experiment, string, error) {
	cs, err := parseFilter(filter, false)
	if err != nil {
		return nil, "", err
	}
	ords, err := parseOrder(orderBy, false)
	if err != nil {
		return nil, "", err
	}
	all, err := s.experiments(`ORDER BY experiment_id`)
	if err != nil {
		return nil, "", err
	}
	stages := map[string]bool{}
	for _, st := range viewTypeStages(viewType) {
		stages[st] = true
	}
	var list []Experiment
	for _, e := range all {
		if stages[e.LifecycleStage] && expMatches(e, cs) {
			list = append(list, e)
		}
	}
	ords = append(ords, order{"attribute", "creation_time", true}, order{"attribute", "experiment_id", false})
	sort.SliceStable(list, func(i, j int) bool {
		for _, o := range ords {
			a, b := expKey(list[i], o), expKey(list[j], o)
			less, equal := a.less(b, o.desc)
			if !equal {
				return less
			}
		}
		return false
	})
	return page(list, pageToken, maxResults)
}

func expKey(e Experiment, o order) sortKey {
	if o.kind == "tag" {
		for _, t := range e.Tags {
			if t.Key == o.key {
				return sortKey{str: t.Value}
			}
		}
		return sortKey{missing: true}
	}
	switch o.key {
	case "name":
		return sortKey{str: e.Name}
	case "experiment_id":
		n, _ := strconv.ParseFloat(e.ExperimentID, 64)
		return sortKey{num: n, isNum: true}
	case "creation_time":
		return sortKey{num: float64(e.CreationTime), isNum: true}
	case "last_update_time":
		return sortKey{num: float64(e.LastUpdateTime), isNum: true}
	}
	return sortKey{missing: true}
}

func expMatches(e Experiment, cs []clause) bool {
	for _, c := range cs {
		var ok bool
		switch {
		case c.kind == "tag":
			val, has := "", false
			for _, t := range e.Tags {
				if t.Key == c.key {
					val, has = t.Value, true
				}
			}
			switch c.op {
			case "IS NULL":
				ok = !has
			case "IS NOT NULL":
				ok = has
			default:
				ok = has && compareStr(val, c)
			}
		case c.key == "name":
			ok = compareStr(e.Name, c)
		case c.key == "experiment_id":
			ok = compareStr(e.ExperimentID, c)
		case c.key == "creation_time":
			ok = compareNum(float64(e.CreationTime), c.op, c.num)
		case c.key == "last_update_time":
			ok = compareNum(float64(e.LastUpdateTime), c.op, c.num)
		}
		if !ok {
			return false
		}
	}
	return true
}
