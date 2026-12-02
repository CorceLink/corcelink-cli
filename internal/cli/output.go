package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/corcelink/corcelink-cli/internal/spec"
)

// print écrit une réponse JSON : -o json (tel quel, indenté), -o id (identifiants), sinon tableau ou fiche.
func (a *app) print(c *spec.Command, body []byte, hint bool) error {
	switch a.output {
	case "json":
		_, err := a.Stdout.Write(pretty(body))
		return err
	}
	v, err := parseJSON(body)
	if err != nil {
		_, err := a.Stdout.Write(body)
		return err
	}
	o, isObj := v.(*object)
	var list []any
	isList := false
	if isObj {
		if d, ok := o.get("data"); ok {
			if l, ok := d.([]any); ok {
				list, isList = l, true
			} else if inner, ok := d.(*object); ok && len(o.keys) <= 2 {
				o = inner
			}
		}
	} else if l, ok := v.([]any); ok {
		list, isList = l, true
	}
	if a.output == "id" {
		if isList {
			for _, e := range list {
				if id := idOf(e); id != "" {
					fmt.Fprintln(a.Stdout, id)
				}
			}
			return nil
		}
		if id := idOf(o); id != "" {
			fmt.Fprintln(a.Stdout, id)
		}
		return nil
	}
	if isList {
		var cols []string
		if c != nil {
			cols = c.Response.Columns
		}
		if len(a.gFields) > 0 {
			cols = a.gFields
		}
		a.table(list, cols)
		if hint && isObj {
			if more, _ := o.get("has_more"); more == true {
				fmt.Fprintln(a.Stderr, a.t("more_pages", o.str("next_cursor")))
			}
		}
		return nil
	}
	if o == nil {
		_, err := a.Stdout.Write(pretty(body))
		return err
	}
	a.sheet(o)
	return nil
}

func idOf(v any) string {
	o, ok := v.(*object)
	if !ok {
		if s, ok := v.(string); ok {
			return s
		}
		return ""
	}
	for _, k := range []string{"id", "address", "name", "code"} {
		if s := o.str(k); s != "" {
			return s
		}
	}
	return ""
}

// table : une ligne par élément, les colonnes choisies (ou les premières valeurs simples).
func (a *app) table(list []any, cols []string) {
	if len(list) == 0 {
		fmt.Fprintln(a.Stdout, a.t("none"))
		return
	}
	if len(cols) == 0 {
		if o, ok := list[0].(*object); ok {
			for _, k := range o.keys {
				if isScalar(o.vals[k]) && len(cols) < 6 {
					cols = append(cols, k)
				}
			}
		}
	}
	if len(cols) == 0 {
		for _, e := range list {
			fmt.Fprintln(a.Stdout, a.cell(e))
		}
		return
	}
	rows := make([][]string, 0, len(list)+1)
	head := make([]string, len(cols))
	for i, c := range cols {
		head[i] = strings.ToUpper(c)
	}
	rows = append(rows, head)
	for _, e := range list {
		o, _ := e.(*object)
		row := make([]string, len(cols))
		for i, c := range cols {
			v, _ := lookup(o, c)
			row[i] = clip(a.cell(v), 48)
		}
		rows = append(rows, row)
	}
	writeRows(a.Stdout, rows)
}

// lookup lit un champ, éventuellement pointé (billing.hourly).
func lookup(o *object, path string) (any, bool) {
	var cur any = o
	for _, p := range strings.Split(path, ".") {
		co, ok := cur.(*object)
		if !ok {
			return nil, false
		}
		cur, ok = co.get(p)
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func clip(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

func writeRows(w io.Writer, rows [][]string) {
	widths := make([]int, len(rows[0]))
	for _, r := range rows {
		for i, c := range r {
			if n := utf8.RuneCountInString(c); n > widths[i] {
				widths[i] = n
			}
		}
	}
	for _, r := range rows {
		var b strings.Builder
		for i, c := range r {
			b.WriteString(c)
			if i < len(r)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-utf8.RuneCountInString(c)+2))
			}
		}
		fmt.Fprintln(w, strings.TrimRight(b.String(), " "))
	}
}

// sheet : une fiche « champ  valeur », les objets dépliés en champs pointés, les listes d'objets numérotées.
func (a *app) sheet(o *object) {
	var rows [][]string
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch x := v.(type) {
		case *object:
			if len(x.keys) == 0 && prefix != "" {
				rows = append(rows, []string{prefix, "-"})
				return
			}
			for _, k := range x.keys {
				name := k
				if prefix != "" {
					name = prefix + "." + k
				}
				walk(name, x.vals[k])
			}
		case []any:
			scalars := true
			for _, e := range x {
				if !isScalar(e) {
					scalars = false
				}
			}
			if scalars {
				rows = append(rows, []string{prefix, a.cell(x)})
				return
			}
			for i, e := range x {
				walk(fmt.Sprintf("%s[%d]", prefix, i), e)
			}
		default:
			rows = append(rows, []string{prefix, a.cell(x)})
		}
	}
	walk("", o)
	if len(rows) == 0 {
		fmt.Fprintln(a.Stdout, a.t("done"))
		return
	}
	writeRows(a.Stdout, rows)
}

var _ = json.Valid
