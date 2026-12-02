package cli

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/corcelink/corcelink-cli/internal/spec"
)

func (a *app) summary(c *spec.Command) string {
	if a.lang == "en" {
		return c.SummaryEN
	}
	return c.SummaryFR
}

func (a *app) groupLabel(n *node) string {
	if n.group != nil {
		if a.lang == "en" && n.group.EN != "" {
			return n.group.EN
		}
		if n.group.FR != "" {
			return n.group.FR
		}
	}
	return "corcelink " + strings.Join(n.words, " ") + " : " + a.t("n_commands", len(n.leaves()))
}

func (a *app) helpRoot(w io.Writer) {
	fmt.Fprintln(w, a.t("root_intro", a.model.APIVersion))
	fmt.Fprintln(w)
	fmt.Fprintln(w, a.t("usage"))
	fmt.Fprintln(w, "  "+a.t("root_usage"))
	fmt.Fprintln(w)
	fmt.Fprintln(w, a.t("groups"))
	var rows [][2]string
	for _, c := range a.root.sortedChildren() {
		label := a.groupLabel(c)
		if c.cmd != nil {
			label = a.summary(c.cmd)
		}
		rows = append(rows, [2]string{c.name, label})
	}
	twoCols(w, rows)
	fmt.Fprintln(w)
	fmt.Fprintln(w, a.t("builtin"))
	twoCols(w, [][2]string{{"login", a.t("b_login")}, {"logout", a.t("b_logout")}, {"config", a.t("b_config")}, {"api", a.t("b_api")},
		{"completion", a.t("b_compl")}, {"version", a.t("b_version")}, {"help", a.t("b_help")}})
	fmt.Fprintln(w)
	a.helpGlobals(w)
	fmt.Fprintln(w)
	fmt.Fprintln(w, a.t("more_help"))
}

func (a *app) helpGlobals(w io.Writer) {
	fmt.Fprintln(w, a.t("global_options"))
	twoCols(w, [][2]string{
		{"-o, --output <table|json|id>", a.t("o_output")},
		{"--profile <" + a.t("h_name") + ">", a.t("o_profile")},
		{"--lang <fr|en>", a.t("o_lang")},
		{"-y, --yes", a.t("o_yes")},
		{"--debug", a.t("o_debug")},
		{"-h, --help", a.t("b_help")},
	})
}

// helpGroup : les commandes d'un groupe, une ligne par action ; les sous-groupes avec leurs actions.
func (a *app) helpGroup(n *node, w io.Writer) {
	title := a.groupLabel(n)
	fmt.Fprintln(w, title)
	fmt.Fprintln(w)
	fmt.Fprintln(w, a.t("usage"))
	fmt.Fprintf(w, "  corcelink %s <…> [options]\n\n", strings.Join(n.words, " "))
	fmt.Fprintln(w, a.t("commands"))
	var rows [][2]string
	for _, c := range n.leaves() {
		usage := strings.Join(c.Words[len(n.words):], " ")
		for _, arg := range c.Args {
			usage += " <" + arg.Name + ">"
		}
		rows = append(rows, [2]string{usage, a.summary(c)})
	}
	twoCols(w, rows)
	fmt.Fprintln(w)
	fmt.Fprintln(w, a.t("more_help"))
}

type flagHelp struct{ left, right string }

// helpCommand : usage, arguments, options (requête, en-têtes, corps), permission, description, exemple.
func (a *app) helpCommand(c *spec.Command) {
	w := a.Stdout
	fmt.Fprintln(w, a.summary(c))
	fmt.Fprintln(w)
	fmt.Fprintln(w, a.t("usage"))
	usage := "  corcelink " + strings.Join(c.Words, " ")
	for _, arg := range c.Args {
		usage += " <" + arg.Name + ">"
	}
	if len(c.Options) > 0 || c.Body != nil {
		usage += " [options]"
	}
	fmt.Fprintln(w, usage)
	fmt.Fprintf(w, "  %s %s\n", c.Method, c.Path)
	if len(c.Scopes) > 0 {
		fmt.Fprintln(w, "  "+a.t("permission", strings.Join(c.Scopes, ", ")))
	}
	if len(c.Args) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, a.t("arguments"))
		var rows [][2]string
		for _, arg := range c.Args {
			r := a.fr(arg.Desc)
			if arg.Example != "" {
				r = a.joinNote(r, a.t("eg", arg.Example))
			}
			rows = append(rows, [2]string{"<" + arg.Name + ">", r})
		}
		twoCols(w, rows)
	}
	var rows, headers [][2]string
	for _, o := range c.Options {
		left := "--" + o.Flag
		if o.Type != "boolean" {
			left += " <" + a.typeName(o.Type) + ">"
		}
		r := a.fr(o.Desc)
		if len(o.Enum) > 0 {
			r = a.joinNote(r, a.t("choices", strings.Join(o.Enum, ", ")))
		}
		if o.Default != "" {
			r = a.joinNote(r, a.t("default", o.Default))
		}
		if o.In == "header" {
			headers = append(headers, [2]string{left, r})
			continue
		}
		rows = append(rows, [2]string{left, r})
	}
	if c.Body != nil {
		for _, f := range c.Body.Fields {
			rows = append(rows, [2]string{"--" + f.Flag + a.valueHint(f), a.fieldNote(f)})
			for _, s := range f.Sub {
				rows = append(rows, [2]string{"  --" + s.Flag + a.valueHint(s), a.fieldNote(s)})
			}
		}
		rows = append(rows, [2]string{"-d, --data <json|@" + a.t("h_file") + "|->", a.t("o_data")})
	}
	rows = append(rows, headers...)
	if c.Response.Kind == "binary" {
		rows = append(rows, [2]string{"--file <" + a.t("h_file") + ">", a.t("o_file")})
	}
	if c.Wait != nil {
		rows = append(rows, [2]string{"--wait", a.t("o_wait", a.waitLabel(c.Wait))}, [2]string{"--timeout <" + a.t("h_duration") + ">", a.t("o_timeout")})
	}
	if c.Response.Paged {
		rows = append(rows, [2]string{"--all", a.t("o_all")})
	}
	if c.Response.Kind == "list" {
		rows = append(rows, [2]string{"--fields <a,b,…>", a.t("o_fields")})
	}
	if len(rows) > 0 {
		fmt.Fprintln(w)
		fmt.Fprintln(w, a.t("options"))
		twoCols(w, rows)
	}
	fmt.Fprintln(w)
	a.helpGlobals(w)
	if c.Description != "" && a.lang == "fr" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, a.t("description"))
		for _, p := range strings.Split(c.Description, "\n") {
			if strings.TrimSpace(p) == "" {
				continue
			}
			for _, l := range wrap(p, 96) {
				fmt.Fprintln(w, "  "+l)
			}
		}
	}
	if a.lang == "en" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, "Descriptions of the fields and of the command: corcelink --lang fr "+strings.Join(c.Words, " ")+" --help, or the API reference.")
	}
	if ex := example(c); ex != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, a.t("example"))
		fmt.Fprintln(w, "  "+ex)
	}
}

// fr : les descriptions de la spécification sont en français ; en anglais, l'aide s'en passe.
func (a *app) fr(s string) string {
	if a.lang == "en" {
		return ""
	}
	return s
}

func (a *app) waitLabel(wt *spec.Wait) string {
	switch {
	case wt.Kind == "operation":
		return a.t("wait_operation")
	case wt.Kind == "gone":
		return a.t("wait_gone")
	case len(wt.Target) > 0:
		return a.t("wait_target", strings.Join(wt.Target, " / "))
	}
	return a.t("wait_resource")
}

func (a *app) typeName(t string) string {
	fr := map[string]string{"string": "texte", "integer": "entier", "number": "nombre", "strings": "texte,…", "map": "clé=valeur", "json": "json", "string-or-strings": "texte"}
	en := map[string]string{"string": "text", "integer": "integer", "number": "number", "strings": "text,…", "map": "key=value", "json": "json", "string-or-strings": "text"}
	if a.lang == "en" {
		return en[t]
	}
	return fr[t]
}

func (a *app) valueHint(f spec.Field) string {
	if f.Type == "boolean" {
		return "[=false]"
	}
	return " <" + a.typeName(f.Type) + ">"
}

func (a *app) fieldNote(f spec.Field) string {
	var notes []string
	if f.Required {
		notes = append(notes, a.t("required"))
	}
	if f.Type == "strings" || f.Type == "map" || f.Type == "string-or-strings" {
		notes = append(notes, a.t("repeatable"))
	}
	r := strings.Join(notes, ", ")
	if d := a.fr(f.Desc); d != "" {
		r = a.joinNote(r, d)
	}
	if len(f.Enum) > 0 {
		r = a.joinNote(r, a.t("choices", strings.Join(f.Enum, ", ")))
	}
	if f.Nullable {
		r = a.joinNote(r, a.t("nullable"))
	}
	if f.Example != "" && len(f.Enum) == 0 {
		r = a.joinNote(r, a.t("eg", f.Example))
	}
	return r
}

func (a *app) joinNote(x, y string) string {
	if x == "" {
		return y
	}
	if y == "" {
		return x
	}
	if a.lang == "en" {
		return x + "; " + y
	}
	return x + " ; " + y
}

// example : la commande avec ses arguments et ses champs obligatoires, tirés des exemples de la spécification.
func example(c *spec.Command) string {
	parts := []string{"corcelink"}
	parts = append(parts, c.Words...)
	for _, arg := range c.Args {
		v := arg.Example
		if v == "" {
			v = "<" + arg.Name + ">"
		}
		parts = append(parts, v)
	}
	if c.Body != nil {
		for _, f := range c.Body.Fields {
			if !f.Required {
				continue
			}
			v := f.Example
			if v == "" && len(f.Enum) > 0 {
				v = f.Enum[0]
			}
			switch {
			case f.Type == "boolean":
				parts = append(parts, "--"+f.Flag)
				continue
			case f.Type == "json":
				var subs []string
				for _, s := range f.Sub {
					if s.Required && s.Example != "" {
						subs = append(subs, "--"+s.Flag+" "+quote(s.Example))
					}
				}
				if len(subs) > 0 {
					parts = append(parts, subs...)
					continue
				}
				v = "@" + f.Name + ".json"
			case v == "":
				v = "<" + f.Name + ">"
			}
			parts = append(parts, "--"+f.Flag, quote(v))
		}
	}
	if c.Wait != nil && c.Method != "GET" {
		parts = append(parts, "--wait")
	}
	return strings.Join(parts, " ")
}

func quote(s string) string {
	if s == "" || strings.ContainsAny(s, " \t'\"$`\\|&;<>()*?[]{}!#") {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	return s
}

// twoCols : deux colonnes, la seconde repliée à 100 caractères.
func twoCols(w io.Writer, rows [][2]string) {
	width := 0
	for _, r := range rows {
		if n := utf8.RuneCountInString(r[0]); n > width {
			width = n
		}
	}
	if width > 34 {
		width = 34
	}
	for _, r := range rows {
		left := r[0]
		pad := width - utf8.RuneCountInString(left)
		lines := wrap(r[1], 100-width-4)
		if pad < 0 {
			fmt.Fprintln(w, "  "+left)
			left, pad = "", width
		}
		if len(lines) == 0 {
			lines = []string{""}
		}
		fmt.Fprintf(w, "  %s%s  %s\n", left, strings.Repeat(" ", pad), lines[0])
		for _, l := range lines[1:] {
			fmt.Fprintf(w, "  %s  %s\n", strings.Repeat(" ", width), l)
		}
	}
}

func wrap(s string, width int) []string {
	if width < 30 {
		width = 30
	}
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && utf8.RuneCountInString(line)+1+utf8.RuneCountInString(word) > width {
			out = append(out, line)
			line = word
			continue
		}
		if line == "" {
			line = word
		} else {
			line += " " + word
		}
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}
