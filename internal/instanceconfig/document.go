package instanceconfig

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

const versionKey = "config_version"
const versionComment = "# Configuration format version; managed by VersionLab."

var bareKey = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type span struct{ from, to int }
type location struct {
	value  span
	line   span
	inline *inlineTable
}
type inlineTable struct {
	start, end int
	members    []inlineMember
}
type inlineMember struct {
	key        string
	expression span
}
type document struct {
	values         map[string]any
	locations      map[string]location
	sections       map[string]any
	tableEnd       map[string]int
	headers        map[string]location
	rootDottedEnd  map[string]int
	inlineSections map[string]*inlineTable
	roots          map[string]location
	rootEnd        int
	newline        string
}

func isSettingKey(key string) bool {
	section, name, ok := strings.Cut(key, ".")
	return ok && bareKey.MatchString(section) && bareKey.MatchString(name)
}

func pathKey(parts []string) string {
	escaped := make([]string, len(parts))
	for i, p := range parts {
		if bareKey.MatchString(p) {
			escaped[i] = p
		} else {
			escaped[i] = fmt.Sprintf("%q", p)
		}
	}
	return strings.Join(escaped, ".")
}

func parseDocument(data []byte) (document, error) {
	d := document{
		values: map[string]any{}, locations: map[string]location{}, sections: map[string]any{},
		tableEnd: map[string]int{}, headers: map[string]location{}, rootDottedEnd: map[string]int{}, inlineSections: map[string]*inlineTable{},
		roots: map[string]location{}, newline: "\n",
	}
	if i := bytes.IndexByte(data, '\n'); i > 0 && data[i-1] == '\r' {
		d.newline = "\r\n"
	}
	root := map[string]any{}
	if err := toml.Unmarshal(data, &root); err != nil {
		var syntax *toml.DecodeError
		if errors.As(err, &syntax) {
			row, column := syntax.Position()
			return document{}, invalid("malformed TOML at line %d, column %d", row, column)
		}
		return document{}, invalid("malformed TOML")
	}
	flattenValues(d.values, nil, root)
	d.sections = root
	parser := unstable.Parser{}
	parser.Reset(data)
	var base []string
	for parser.NextExpression() {
		node := parser.Expression()
		switch node.Kind {
		case unstable.Table, unstable.ArrayTable:
			parts, first, end := nodeKeys(node)
			base = parts
			if node.Kind == unstable.Table && len(base) == 1 {
				section := pathKey(base)
				line := span{lineStart(data, first), lineEnd(data, end)}
				d.tableEnd[section] = line.to
				d.headers[section] = location{line: line, value: span{first, end}}
			}
		case unstable.KeyValue:
			keys, first, keyEnd := nodeKeys(node)
			parts := append(append([]string(nil), base...), keys...)
			key := pathKey(parts)
			start := afterEqual(data, keyEnd)
			end := valueEnd(data, start)
			where := location{value: span{start, end}, line: span{lineStart(data, first), lineEnd(data, end)}}
			d.locations[key] = where
			if len(base) == 0 {
				d.rootEnd = where.line.to
				if len(keys) > 1 {
					d.rootDottedEnd[pathKey(keys[:1])] = where.line.to
				}
				if len(keys) == 1 {
					d.roots[key] = where
				}
			}
			if len(base) == 1 {
				d.tableEnd[pathKey(base)] = where.line.to
			}
			if node.Value().Kind == unstable.InlineTable {
				table := indexInline(data, d.locations, parts, node.Value(), start, end, where.line)
				if len(parts) == 1 {
					d.inlineSections[key] = table
				}
			}
		}
	}
	if parser.Error() != nil {
		return document{}, invalid("malformed TOML")
	}
	return d, nil
}

func nodeKeys(node *unstable.Node) (parts []string, first, end int) {
	keys := node.Key()
	for keys.Next() {
		k := keys.Node()
		if len(parts) == 0 {
			first = int(k.Raw.Offset)
		}
		end = int(k.Raw.Offset + k.Raw.Length)
		parts = append(parts, string(k.Data))
	}
	return
}

func indexInline(data []byte, locations map[string]location, base []string, node *unstable.Node, start, end int, line span) *inlineTable {
	table := &inlineTable{start: start, end: end}
	members := node.Children()
	for members.Next() {
		member := members.Node()
		if member.Kind != unstable.KeyValue {
			continue
		}
		names, memberStart, keyEnd := nodeKeys(member)
		parts := append(append([]string(nil), base...), names...)
		key := pathKey(parts)
		begin := afterEqual(data, keyEnd)
		finish := valueEnd(data, begin)
		locations[key] = location{value: span{begin, finish}, line: line, inline: table}
		table.members = append(table.members, inlineMember{key: key, expression: span{memberStart, finish}})
		if member.Value().Kind == unstable.InlineTable {
			indexInline(data, locations, parts, member.Value(), begin, finish, line)
		}
	}
	return table
}

func flattenValues(out map[string]any, base []string, root map[string]any) {
	for k, v := range root {
		path := append(append([]string(nil), base...), k)
		if child, ok := v.(map[string]any); ok {
			if len(child) == 0 {
				out[pathKey(path)] = child
			}
			flattenValues(out, path, child)
		} else {
			out[pathKey(path)] = v
		}
	}
}

func lineStart(data []byte, pos int) int { return bytes.LastIndexByte(data[:pos], '\n') + 1 }
func lineEnd(data []byte, pos int) int {
	if i := bytes.IndexByte(data[pos:], '\n'); i >= 0 {
		return pos + i + 1
	}
	return len(data)
}

func afterEqual(data []byte, pos int) int {
	for pos < len(data) && (data[pos] == ' ' || data[pos] == '\t' || data[pos] == '=') {
		pos++
	}
	return pos
}

// The parser supplies trustworthy key offsets but not full byte ranges for
// values like arrays and inline tables. This scanner locates the end of a
// syntactically validated expression, including nested values and comments.
func valueEnd(data []byte, start int) int {
	depth := 0
	for i := start; i < len(data); i++ {
		switch data[i] {
		case '\'', '"':
			i = stringEnd(data, i) - 1
		case '[', '{':
			depth++
		case ']', '}':
			if depth == 0 {
				return trimEnd(data, start, i)
			}
			depth--
		case ',', '\n', '\r':
			if depth == 0 {
				return trimEnd(data, start, i)
			}
		case '#':
			if depth == 0 {
				return trimEnd(data, start, i)
			}
			i = lineEnd(data, i) - 1
		}
	}
	return trimEnd(data, start, len(data))
}

func trimEnd(data []byte, start, end int) int {
	for end > start && (data[end-1] == ' ' || data[end-1] == '\t') {
		end--
	}
	return end
}

func stringEnd(data []byte, start int) int {
	quote := data[start]
	triple := start+2 < len(data) && data[start+1] == quote && data[start+2] == quote
	i := start + 1
	if triple {
		i += 2
	}
	for i < len(data) {
		if quote == '"' && data[i] == '\\' {
			i += 2
			continue
		}
		if data[i] == quote {
			if !triple {
				return i + 1
			}
			if i+2 < len(data) && data[i+1] == quote && data[i+2] == quote {
				i += 3
				// TOML permits up to two literal quote characters immediately before
				// the closing triple delimiter.
				for i < len(data) && data[i] == quote {
					i++
				}
				return i
			}
		}
		i++
	}
	return len(data)
}

type edit struct {
	from, to int
	text     string
}

func applyEdits(data []byte, edits []edit) ([]byte, error) {
	if len(edits) == 0 {
		return data, nil
	}
	sort.SliceStable(edits, func(i, j int) bool {
		if edits[i].from != edits[j].from {
			return edits[i].from < edits[j].from
		}
		return edits[i].to < edits[j].to
	})
	var out bytes.Buffer
	pos := 0
	for _, e := range edits {
		if e.from < pos || e.to < e.from || e.to > len(data) {
			return nil, invalid("overlapping configuration edits")
		}
		out.Write(data[pos:e.from])
		out.WriteString(e.text)
		pos = e.to
	}
	out.Write(data[pos:])
	return out.Bytes(), nil
}

func renderValue(value any) (string, error) {
	buf, err := toml.Marshal(map[string]any{"value": value})
	if err != nil {
		return "", invalid("cannot encode setting")
	}
	rendered, ok := strings.CutPrefix(string(buf), "value = ")
	if !ok {
		return "", invalid("cannot encode setting")
	}
	return strings.TrimSuffix(rendered, "\n"), nil
}

func renderSetting(s Setting, value any, qualified bool, newline string) (string, error) {
	literal, err := renderValue(value)
	if err != nil {
		return "", err
	}
	def, err := renderValue(s.Default)
	if err != nil {
		return "", err
	}
	def = strings.ReplaceAll(def, "\n", " ")
	_, field, _ := strings.Cut(s.Key, ".")
	if qualified {
		field = s.Key
	}
	var b strings.Builder
	for _, line := range strings.Split(s.Description, "\n") {
		fmt.Fprintf(&b, "# %s%s", line, newline)
	}
	restart := "no (live)"
	if s.Restart {
		restart = "yes"
	}
	fmt.Fprintf(&b, "# Default: %s. Restart required: %s.%s", def, restart, newline)
	if s.Constraints != "" {
		fmt.Fprintf(&b, "# Supported: %s%s", strings.ReplaceAll(s.Constraints, "\n", " "), newline)
	}
	if s.Sensitive {
		fmt.Fprintf(&b, "# Sensitive: prefer an environment variable or a mounted secret file.%s", newline)
	}
	if s.SecretFileKey != "" {
		fmt.Fprintf(&b, "# Mounted secret file setting: %s.%s", s.SecretFileKey, newline)
	}
	if len(s.Env) != 0 {
		fmt.Fprintf(&b, "# Environment: %s.%s", strings.Join(s.Env, ", "), newline)
	}
	fmt.Fprintf(&b, "%s = %s%s%s", field, strings.ReplaceAll(literal, "\n", newline), newline, newline)
	return b.String(), nil
}

func (m *Manager) fullDocument(seed map[string]any, version int64) ([]byte, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "# VersionLab instance configuration. Environment overrides do not change this file.\n%s\n%s = %d\n\n", versionComment, versionKey, version)
	grouped, sections := group(m.schema)
	for _, section := range sections {
		fmt.Fprintf(&b, "[%s]\n", section)
		for _, s := range grouped[section] {
			v, ok := seed[s.Key]
			if !ok {
				v = s.Default
			}
			rendered, err := renderSetting(s, v, false, "\n")
			if err != nil {
				return nil, err
			}
			b.WriteString(rendered)
		}
	}
	return []byte(strings.TrimRight(b.String(), "\n") + "\n"), nil
}

func group(settings []Setting) (map[string][]Setting, []string) {
	sections := []string{}
	grouped := make(map[string][]Setting)
	for _, s := range settings {
		section, _, _ := strings.Cut(s.Key, ".")
		if _, ok := grouped[section]; !ok {
			sections = append(sections, section)
		}
		grouped[section] = append(grouped[section], s)
	}
	return grouped, sections
}

func updateDocument(data []byte, doc document, replacements map[string]any) ([]byte, error) {
	edits := make([]edit, 0, len(replacements))
	for _, key := range sortedKeys(replacements) {
		where, ok := doc.locations[key]
		if !ok {
			return nil, invalid("cannot locate setting %s in TOML", key)
		}
		value := replacements[key]
		literal, err := renderValue(value)
		if err != nil {
			return nil, err
		}
		literal = strings.ReplaceAll(literal, "\n", doc.newline)
		previous := data[where.value.from:where.value.to]
		if list, ok := value.([]string); ok && bytes.Contains(previous, []byte("\n")) {
			literal, err = renderMultilineList(list, previous, doc.newline)
			if err != nil {
				return nil, err
			}
		}
		edits = append(edits, edit{where.value.from, where.value.to, literal})
	}
	return applyEdits(data, edits)
}

// Keep the shape and administrator comments of an edited multiline list.
// Comments on removed entries are retained as standalone comments in the list.
func renderMultilineList(values []string, previous []byte, newline string) (string, error) {
	var out strings.Builder
	out.WriteString("[" + newline)
	for i := 0; i < len(previous); i++ {
		switch previous[i] {
		case '\'', '"':
			i = stringEnd(previous, i) - 1
		case '#':
			end := lineEnd(previous, i)
			comment := strings.TrimRight(string(previous[i:end]), "\r\n")
			out.WriteString("  " + comment + newline)
			i = end - 1
		}
	}
	for _, value := range values {
		encoded, err := renderValue(value)
		if err != nil {
			return "", err
		}
		out.WriteString("  " + strings.ReplaceAll(encoded, "\n", newline) + "," + newline)
	}
	out.WriteString("]")
	return out.String(), nil
}

func (m *Manager) targetVersion() int64 {
	version := CurrentVersion
	for _, step := range m.opts.Migrations {
		if step.Version > version {
			version = step.Version
		}
	}
	return version
}

func (m *Manager) prepare(data []byte) ([]byte, document, []string, bool, error) {
	version := m.targetVersion()
	d, err := parseDocument(data)
	if err != nil {
		return nil, document{}, nil, false, err
	}
	oldVersion := int64(0)
	if old, ok := d.sections[versionKey]; ok {
		var typed bool
		oldVersion, typed = old.(int64)
		if !typed || oldVersion < 0 {
			return nil, document{}, nil, false, invalid("%s must be a nonnegative integer", versionKey)
		}
	}
	if oldVersion > version {
		return nil, document{}, nil, false, invalid("configuration version %d is newer than this release supports (%d)", oldVersion, version)
	}
	if len(data) == 0 {
		data, err = m.fullDocument(m.opts.Seed, version)
		if err != nil {
			return nil, document{}, nil, false, err
		}
		d, err = parseDocument(data)
		return data, d, nil, false, err
	}
	data, d, moved, notes, destructive, err := m.migrate(data, d, oldVersion)
	if err != nil {
		return nil, document{}, nil, false, err
	}
	data, err = m.insertMissing(data, d, moved, oldVersion, version)
	if err != nil {
		return nil, document{}, nil, false, err
	}
	d, err = parseDocument(data)
	return data, d, notes, destructive, err
}

func (m *Manager) migrate(data []byte, d document, oldVersion int64) ([]byte, document, map[string]any, []string, bool, error) {
	steps := append([]Migration(nil), m.opts.Migrations...)
	sort.SliceStable(steps, func(i, j int) bool { return steps[i].Version < steps[j].Version })
	staged := map[string]any{}
	removed := map[string]bool{}
	retiredSections := map[string]bool{}
	notes := []string{}
	lookup := func(key string) (any, bool) {
		if removed[key] {
			return nil, false
		}
		if v, ok := staged[key]; ok {
			return v, true
		}
		v, ok := d.values[key]
		return v, ok
	}
	drop := func(key string) { delete(staged, key); removed[key] = true }
	for _, step := range steps {
		if oldVersion < step.Version {
			for _, section := range step.RetiredSections {
				if value, ok := d.sections[section]; ok {
					if _, isTable := value.(map[string]any); !isTable {
						return nil, document{}, nil, nil, false, invalid("section %s must be a TOML table", section)
					}
					retiredSections[section] = true
				}
			}
		}
		for _, old := range sortedKeys(step.Renames) {
			newKey := step.Renames[old]
			if v, ok := lookup(old); ok {
				if oldVersion >= step.Version {
					notes = append(notes, fmt.Sprintf("deprecated setting %s (use %s)", old, newKey))
					continue
				}
				if _, exists := lookup(newKey); !exists {
					staged[newKey] = v
					delete(removed, newKey)
				}
				drop(old)
				notes = append(notes, fmt.Sprintf("deprecated setting %s migrated to %s", old, newKey))
			}
		}
		for _, old := range step.Removed {
			if _, ok := lookup(old); ok {
				if oldVersion >= step.Version {
					notes = append(notes, fmt.Sprintf("deprecated setting %s is no longer used", old))
					continue
				}
				drop(old)
				notes = append(notes, fmt.Sprintf("deprecated setting %s removed", old))
			}
		}
	}
	edits := []edit{}
	inline := map[*inlineTable]map[string]bool{}
	for _, key := range sortedKeys(removed) {
		where, ok := d.locations[key]
		if !ok {
			if _, exists := d.values[key]; exists {
				return nil, document{}, nil, nil, false, invalid("cannot locate deprecated setting %s", key)
			}
			continue
		}
		if where.inline == nil {
			edits = append(edits, removeLineKeepingComment(data, where))
		} else {
			if inline[where.inline] == nil {
				inline[where.inline] = map[string]bool{}
			}
			inline[where.inline][key] = true
		}
	}
	for table, drop := range inline {
		// Only deprecated entries are removed. Use contiguous groups so adjacent
		// removals consume exactly one delimiter without overlapping edits.
		for i := 0; i < len(table.members); {
			if !drop[table.members[i].key] {
				i++
				continue
			}
			begin := i
			for i < len(table.members) && drop[table.members[i].key] {
				i++
			}
			if i < len(table.members) {
				edits = append(edits, edit{table.members[begin].expression.from, table.members[i].expression.from, ""})
			} else if begin > 0 {
				edits = append(edits, edit{table.members[begin-1].expression.to, table.members[i-1].expression.to, ""})
			} else {
				edits = append(edits, edit{table.members[begin].expression.from, table.members[i-1].expression.to, ""})
			}
		}
	}
	edited, err := applyEdits(data, edits)
	if err != nil {
		return nil, document{}, nil, nil, false, err
	}
	d, err = parseDocument(edited)
	if err != nil {
		return nil, document{}, nil, nil, false, err
	}
	prune := []edit{}
	for _, section := range sortedKeys(retiredSections) {
		if members, ok := d.sections[section].(map[string]any); !ok || len(members) != 0 {
			continue
		}
		where, located := d.headers[section]
		if !located {
			where, located = d.roots[section]
		}
		if located {
			prune = append(prune, removeLineKeepingComment(edited, where))
		}
	}
	if len(prune) > 0 {
		edited, err = applyEdits(edited, prune)
		if err != nil {
			return nil, document{}, nil, nil, false, err
		}
		d, err = parseDocument(edited)
	}
	return edited, d, staged, notes, len(edits)+len(prune) > 0, err
}

// Keep a trailing administrator comment when removing a retired TOML statement.
func removeLineKeepingComment(data []byte, where location) edit {
	comment := ""
	if idx := bytes.IndexByte(data[where.value.to:where.line.to], '#'); idx >= 0 {
		comment = string(data[where.value.to+idx : where.line.to])
	}
	return edit{where.line.from, where.line.to, comment}
}

func (m *Manager) insertMissing(data []byte, d document, moved map[string]any, oldVersion, version int64) ([]byte, error) {
	for _, s := range m.schema {
		section, _, _ := strings.Cut(s.Key, ".")
		if existing, ok := d.sections[section]; ok {
			if _, isTable := existing.(map[string]any); !isTable {
				return nil, invalid("section %s must be a TOML table", section)
			}
		}
	}
	for key := range moved {
		if _, ok := m.byKey[key]; !ok {
			return nil, invalid("migration has no schema destination for %s", key)
		}
	}
	grouped, sections := group(m.schema)
	at := map[int]string{}
	var end strings.Builder
	var edits []edit
	if oldVersion != version {
		if where, ok := d.locations[versionKey]; ok {
			edits = append(edits, edit{where.value.from, where.value.to, fmt.Sprint(version)})
		} else {
			at[d.rootEnd] += fmt.Sprintf("%s%s%s = %d%s%s", versionComment, d.newline, versionKey, version, d.newline, d.newline)
		}
	}
	for _, section := range sections {
		missing := []Setting{}
		for _, s := range grouped[section] {
			if _, exists := d.values[s.Key]; !exists {
				missing = append(missing, s)
			}
		}
		if len(missing) == 0 {
			continue
		}
		lineAt, inTable := d.tableEnd[section]
		if table := d.inlineSections[section]; table != nil {
			items := []string{}
			for _, s := range missing {
				value := m.reconciledValue(s, moved)
				rendered, err := renderSetting(s, value, true, d.newline)
				if err != nil {
					return nil, err
				}
				lines := strings.Split(rendered, d.newline)
				for _, line := range lines {
					if strings.HasPrefix(line, "# ") {
						at[d.roots[section].line.from] += "# " + s.Key + ": " + strings.TrimPrefix(line, "# ") + d.newline
					}
				}
				_, name, _ := strings.Cut(s.Key, ".")
				literal, err := renderValue(value)
				if err != nil {
					return nil, err
				}
				items = append(items, name+" = "+literal)
			}
			pos := trimEnd(data, table.start+1, table.end-1)
			prefix := " "
			if len(table.members) > 0 {
				prefix = ", "
			}
			edits = append(edits, edit{pos, pos, prefix + strings.Join(items, ", ")})
			continue
		}
		dottedAt, dotted := d.rootDottedEnd[section]
		if !inTable && !dotted {
			fmt.Fprintf(&end, "%s[%s]%s", d.newline, section, d.newline)
		}
		for _, s := range missing {
			rendered, err := renderSetting(s, m.reconciledValue(s, moved), dotted, d.newline)
			if err != nil {
				return nil, err
			}
			switch {
			case inTable:
				at[lineAt] += rendered
			case dotted:
				at[dottedAt] += rendered
			default:
				end.WriteString(rendered)
			}
		}
	}
	at[len(data)] += end.String()
	for pos, insert := range at {
		if insert == "" {
			continue
		}
		if pos > 0 && data[pos-1] != '\n' {
			insert = d.newline + insert
		}
		edits = append(edits, edit{pos, pos, insert})
	}
	return applyEdits(data, edits)
}

func (m *Manager) reconciledValue(s Setting, moved map[string]any) any {
	if v, ok := moved[s.Key]; ok {
		return v
	}
	if v, ok := m.opts.Seed[s.Key]; ok {
		return v
	}
	return s.Default
}

func (m *Manager) unknown(d document) []string {
	warnings := []string{}
	for _, key := range sortedKeys(d.values) {
		if key == versionKey {
			continue
		}
		if _, ok := m.byKey[key]; ok {
			continue
		}
		if _, emptyTable := d.values[key].(map[string]any); emptyTable {
			known := false
			for _, s := range m.schema {
				if strings.HasPrefix(s.Key, key+".") {
					known = true
					break
				}
			}
			if known {
				continue
			}
		}
		warnings = append(warnings, fmt.Sprintf("unknown setting %q is ignored", key))
	}
	return warnings
}
