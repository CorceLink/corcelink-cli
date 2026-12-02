// Package cli est la ligne de commande CorceLink : l'arbre des commandes vient du modèle généré depuis la
// spécification OpenAPI (internal/spec), le reste (clé, profils, sorties, attente, aide) est écrit à la main.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/corcelink/corcelink-cli/internal/api"
	"github.com/corcelink/corcelink-cli/internal/spec"
)

// Codes de sortie.
const (
	exitOK       = 0
	exitError    = 1 // erreur de l'API ou du réseau, opération en échec, confirmation refusée
	exitUsage    = 2 // commande mal formée
	exitTimeout  = 3 // --wait : délai dépassé
	exitNotFound = 4 // 404
)

// Options : ce que main donne à la ligne de commande (remplaçable dans les tests).
type Options struct {
	Version    string
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
	Env        func(string) string
	StdinTTY   bool
	StdoutTTY  bool
	StderrTTY  bool
	ReadSecret func() (string, error) // saisie de la clé sans écho
	HTTP       *http.Client
	Sleep      func(time.Duration)
	Poll       time.Duration // pause entre deux lectures de --wait
}

type app struct {
	Options
	model   *spec.Model
	root    *node
	lang    string
	output  string
	profile string
	cfg     *config

	// Options générales lues sur la ligne
	gHelp, gYes, gDebug, gWait, gAll bool
	gOutput, gProfile, gLang         string
	gTimeout                         time.Duration
	gFields                          []string
	gData, gFile                     string
	gDataSet, gFileSet               bool
	gEndpoint                        string
}

// usageError : commande mal formée (code 2).
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

// exitErr : erreur déjà écrite, avec son code.
type exitErr struct{ code int }

func (e exitErr) Error() string { return fmt.Sprintf("code %d", e.code) }

// Main lance une commande et rend son code de sortie.
func Main(args []string, o Options) int {
	if o.Env == nil {
		o.Env = os.Getenv
	}
	if o.Sleep == nil {
		o.Sleep = time.Sleep
	}
	if o.Poll == 0 {
		o.Poll = 2 * time.Second
	}
	if o.Stdin == nil {
		o.Stdin = os.Stdin
	}
	a := &app{Options: o, gTimeout: 10 * time.Minute}
	m, err := spec.Load()
	if err != nil {
		fmt.Fprintln(a.Stderr, "modèle des commandes illisible :", err)
		return exitError
	}
	a.model = m
	a.root = buildTree(m)
	err = a.run(args)
	if err == nil {
		return exitOK
	}
	var ue usageError
	var ee exitErr
	prefix := "corcelink : "
	if a.lang == "en" {
		prefix = "corcelink: "
	}
	switch {
	case errors.As(err, &ue):
		fmt.Fprintln(a.Stderr, prefix+ue.msg)
		return exitUsage
	case errors.As(err, &ee):
		return ee.code
	default:
		fmt.Fprintln(a.Stderr, prefix+err.Error())
		return exitError
	}
}

// ---- Arbre des commandes

type node struct {
	name     string
	words    []string
	children map[string]*node
	cmd      *spec.Command
	group    *spec.Group
}

func buildTree(m *spec.Model) *node {
	root := &node{children: map[string]*node{}}
	add := func(words []string) *node {
		n := root
		for i, w := range words {
			c, ok := n.children[w]
			if !ok {
				c = &node{name: w, words: append([]string{}, words[:i+1]...), children: map[string]*node{}}
				n.children[w] = c
			}
			n = c
		}
		return n
	}
	for i := range m.Groups {
		add(m.Groups[i].Words).group = &m.Groups[i]
	}
	for i := range m.Commands {
		add(m.Commands[i].Words).cmd = &m.Commands[i]
	}
	return root
}

func (n *node) sortedChildren() []*node {
	out := make([]*node, 0, len(n.children))
	for _, c := range n.children {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// leaves : toutes les commandes sous un nœud.
func (n *node) leaves() []*spec.Command {
	var out []*spec.Command
	if n.cmd != nil {
		out = append(out, n.cmd)
	}
	for _, c := range n.sortedChildren() {
		out = append(out, c.leaves()...)
	}
	return out
}

var builtins = []string{"login", "logout", "config", "api", "completion", "version", "help"}

// ---- Options générales

type globalDef struct {
	long, short string
	value       bool
}

var globals = []globalDef{
	{"output", "o", true}, {"profile", "", true}, {"lang", "", true}, {"yes", "y", false}, {"debug", "", false}, {"help", "h", false},
	{"wait", "", false}, {"timeout", "", true}, {"all", "", false}, {"fields", "", true}, {"data", "d", true}, {"file", "", true},
}

func findGlobal(name string, short bool) *globalDef {
	for i := range globals {
		if (!short && globals[i].long == name) || (short && globals[i].short != "" && globals[i].short == name) {
			return &globals[i]
		}
	}
	return nil
}

func (a *app) setGlobal(g *globalDef, val string) error {
	switch g.long {
	case "output":
		if val != "table" && val != "json" && val != "id" {
			return usageError{a.t("bad_output")}
		}
		a.gOutput = val
	case "profile":
		a.gProfile = val
	case "lang":
		if val != "fr" && val != "en" {
			return usageError{a.t("bad_lang")}
		}
		a.gLang = val
	case "yes":
		a.gYes = val != "false"
	case "debug":
		a.gDebug = val != "false"
	case "help":
		a.gHelp = true
	case "wait":
		a.gWait = val != "false"
	case "timeout":
		d, err := time.ParseDuration(val)
		if err != nil || d <= 0 {
			return usageError{a.t("bad_timeout")}
		}
		a.gTimeout = d
	case "all":
		a.gAll = val != "false"
	case "fields":
		a.gFields = nil
		for _, f := range strings.Split(val, ",") {
			if f = strings.TrimSpace(f); f != "" {
				a.gFields = append(a.gFields, f)
			}
		}
	case "data":
		a.gData, a.gDataSet = val, true
	case "file":
		a.gFile, a.gFileSet = val, true
	}
	return nil
}

// token : un élément de la ligne, après le tri des options générales.
type token struct {
	flag     string // nom long sans tirets ; vide pour un mot
	value    string
	hasValue bool
	word     string
	raw      string
}

// split sépare les options générales (lues tout de suite) du reste : mots et options propres à la commande.
func (a *app) split(args []string) ([]token, error) {
	var out []token
	for i := 0; i < len(args); i++ {
		s := args[i]
		if s == "--" {
			for _, w := range args[i+1:] {
				out = append(out, token{word: w, raw: w})
			}
			break
		}
		if s == "-" || !strings.HasPrefix(s, "-") {
			out = append(out, token{word: s, raw: s})
			continue
		}
		name, val, has := strings.TrimLeft(s, "-"), "", false
		if k, v, ok := strings.Cut(name, "="); ok {
			name, val, has = k, v, true
		}
		short := !strings.HasPrefix(s, "--")
		if g := findGlobal(name, short); g != nil {
			if g.value && !has {
				if i+1 >= len(args) {
					return nil, usageError{a.t("missing_value", g.long)}
				}
				i++
				val = args[i]
			} else if !g.value && !has {
				val = "true"
			}
			if err := a.setGlobal(g, val); err != nil {
				return nil, err
			}
			continue
		}
		if short {
			return nil, usageError{a.t("unknown_option", name)}
		}
		out = append(out, token{flag: name, value: val, hasValue: has, raw: s})
	}
	return out, nil
}

// setup : configuration, profil, langue, sortie (après la lecture des options générales).
func (a *app) setup() error {
	cfg, err := loadConfig(configPath(a.Env))
	if err != nil {
		a.lang = detectLang(a.gLang, "", a.Env)
		return fmt.Errorf("%s : %w", configPath(a.Env), err)
	}
	a.cfg = cfg
	a.profile = cfg.profileName(a.gProfile, a.Env)
	p := cfg.profile(a.profile)
	a.lang = detectLang(a.gLang, p.Lang, a.Env)
	a.output = "table"
	if p.Output == "json" || p.Output == "id" {
		a.output = p.Output
	}
	if a.gOutput != "" {
		a.output = a.gOutput
	}
	return nil
}

func (a *app) endpoint() string {
	if a.gEndpoint != "" {
		return a.gEndpoint
	}
	if v := a.Env("CORCELINK_API_ENDPOINT"); v != "" {
		return v
	}
	if p := a.cfg.profile(a.profile); p.Endpoint != "" {
		return p.Endpoint
	}
	return api.DefaultEndpoint
}

// apiKey : CORCELINK_API_KEY, sinon la clé du profil.
func (a *app) apiKey() (string, error) {
	if v := strings.TrimSpace(a.Env("CORCELINK_API_KEY")); v != "" {
		return v, nil
	}
	if k := a.cfg.profile(a.profile).APIKey; k != "" {
		return k, nil
	}
	fmt.Fprintln(a.Stderr, a.t("no_key"))
	return "", exitErr{exitError}
}

func (a *app) client(key string) *api.Client {
	c := api.New(a.endpoint(), key, a.lang, "corcelink-cli/"+a.Version+" (API "+a.model.APIVersion+")")
	if a.HTTP != nil {
		c.HTTP = a.HTTP
	}
	c.Sleep = a.Sleep
	if a.gDebug {
		c.Debug = func(s string) { fmt.Fprintln(a.Stderr, "debug :", s) }
	}
	return c
}

func (a *app) ctx() context.Context { return context.Background() }

// run : lit la ligne, puis lance l'outil ou la commande générée.
func (a *app) run(args []string) error {
	if len(args) > 0 && args[0] == "__complete" {
		_ = a.setup()
		if a.cfg == nil {
			a.cfg = &config{Profiles: map[string]*profile{}}
		}
		return a.complete(args[1:])
	}
	toks, err := a.split(args)
	if err != nil {
		a.lang = detectLang(a.gLang, "", a.Env)
		return err
	}
	if err := a.setup(); err != nil {
		return err
	}
	if len(toks) > 0 && toks[0].flag == "" {
		switch toks[0].word {
		case "login":
			return a.login(toks[1:])
		case "logout":
			return a.logout(toks[1:])
		case "config":
			return a.configCmd(toks[1:])
		case "api":
			return a.apiCmd(toks[1:])
		case "completion":
			return a.completion(toks[1:])
		case "version":
			fmt.Fprintln(a.Stdout, a.t("version_line", a.Version, a.model.APIVersion))
			return nil
		case "help":
			a.gHelp = true
			toks = toks[1:]
		}
	}
	// Mots de la commande
	n := a.root
	i := 0
	for ; i < len(toks); i++ {
		t := toks[i]
		if t.flag != "" {
			if n.cmd == nil {
				if a.gHelp {
					break
				}
				return usageError{a.t("unknown_option", t.flag)}
			}
			break
		}
		if n.cmd != nil {
			break // la suite : arguments
		}
		c, ok := n.children[t.word]
		if !ok {
			if a.gHelp && n == a.root {
				break
			}
			return a.unknownCommand(n, t.word)
		}
		n = c
	}
	if n.cmd == nil || a.gHelp {
		if n.cmd != nil {
			a.helpCommand(n.cmd)
			return nil
		}
		if n == a.root {
			a.helpRoot(a.Stdout)
		} else {
			a.helpGroup(n, a.Stdout)
		}
		if a.gHelp || n == a.root {
			return nil
		}
		return exitErr{exitUsage}
	}
	return a.execute(n.cmd, toks[i:])
}

func (a *app) unknownCommand(n *node, word string) error {
	var cands []string
	for name := range n.children {
		cands = append(cands, name)
	}
	if n == a.root {
		cands = append(cands, builtins...)
	}
	msg := a.t("unknown_command", strings.TrimSpace(strings.Join(append(append([]string{}, n.words...), word), " ")))
	if best := closest(word, cands); best != "" {
		msg += "\n" + a.t("did_you_mean", strings.TrimSpace(strings.Join(append(append([]string{"corcelink"}, n.words...), best), " ")))
	}
	return usageError{msg}
}

// closest : le candidat le plus proche (distance d'édition), s'il l'est assez.
func closest(word string, cands []string) string {
	best, bestD := "", 1<<30
	for _, c := range cands {
		d := editDistance(word, c)
		if strings.HasPrefix(c, word) && len(word) >= 2 {
			d = 1
		}
		if d < bestD || (d == bestD && c < best) {
			best, bestD = c, d
		}
	}
	if bestD <= max(2, len(word)/3) {
		return best
	}
	return ""
}

// editDistance : distance d'édition, une inversion de deux lettres voisines comptant pour une (nmae → name).
func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	d := make([][]int, len(ra)+1)
	for i := range d {
		d[i] = make([]int, len(rb)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(ra); i++ {
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(ra)][len(rb)]
}
