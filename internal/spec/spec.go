// Package spec porte le modèle des commandes, écrit par internal/gen depuis la spécification OpenAPI de l'API
// CorceLink v1, et embarqué dans le binaire.
package spec

//go:generate go run ../gen ../../openapi/corcelink-api-v1.json commandes.json

import (
	_ "embed"
	"encoding/json"
	"sync"
)

//go:embed commandes.json
var raw []byte

var (
	once   sync.Once
	model  *Model
	errMod error
)

// Load lit le modèle embarqué (une fois).
func Load() (*Model, error) {
	once.Do(func() {
		model = &Model{}
		errMod = json.Unmarshal(raw, model)
	})
	return model, errMod
}

// Model : le modèle de toutes les commandes générées.
type Model struct {
	APIVersion string    `json:"api_version"`
	Groups     []Group   `json:"groups"`
	Commands   []Command `json:"commands"`
}

type Group struct {
	Words []string `json:"words"`
	FR    string   `json:"fr"`
	EN    string   `json:"en"`
}

type Command struct {
	Words       []string `json:"words"`
	OperationID string   `json:"operation_id"`
	Method      string   `json:"method"`
	Path        string   `json:"path"`
	SummaryFR   string   `json:"summary_fr"`
	SummaryEN   string   `json:"summary_en"`
	Description string   `json:"description,omitempty"`
	Scopes      []string `json:"scopes,omitempty"`
	Args        []Arg    `json:"args,omitempty"`
	Options     []Option `json:"options,omitempty"`
	Body        *Body    `json:"body,omitempty"`
	Response    Response `json:"response"`
	Wait        *Wait    `json:"wait,omitempty"`
	Destructive bool     `json:"destructive,omitempty"`
}

type Arg struct {
	Name    string `json:"name"`
	Example string `json:"example,omitempty"`
	Pattern string `json:"pattern,omitempty"`
	Desc    string `json:"desc,omitempty"`
}

// Option : paramètre de la requête (in = query) ou en-tête (in = header).
type Option struct {
	Flag    string   `json:"flag"`
	Name    string   `json:"name"`
	In      string   `json:"in"`
	Type    string   `json:"type"`
	Enum    []string `json:"enum,omitempty"`
	Default string   `json:"default,omitempty"`
	Desc    string   `json:"desc,omitempty"`
}

type Body struct {
	Required bool    `json:"required"`
	Fields   []Field `json:"fields"`
}

// Field : champ du corps. Type : string, integer, number, boolean, strings (liste de textes), map (clé=valeur),
// json (objet ou liste d'objets, donné en JSON), string-or-strings. Sub : champs d'un objet, en options pointées.
type Field struct {
	Flag     string   `json:"flag"`
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	Nullable bool     `json:"nullable,omitempty"`
	Required bool     `json:"required,omitempty"`
	Enum     []string `json:"enum,omitempty"`
	Example  string   `json:"example,omitempty"`
	Desc     string   `json:"desc,omitempty"`
	Sub      []Field  `json:"sub,omitempty"`
}

// Response : kind = list (data est une liste), object, empty (204), binary (PDF, zone DNS).
type Response struct {
	Kind    string   `json:"kind"`
	Wrapped bool     `json:"wrapped,omitempty"`
	Paged   bool     `json:"paged,omitempty"`
	Media   string   `json:"media,omitempty"`
	Columns []string `json:"columns,omitempty"`
	Schema  string   `json:"schema,omitempty"`
}

// Wait : ce que --wait attend. operation : l'opération renvoyée ; resource : la ressource relue par get jusqu'à un
// état stable (ou l'état cible) ; gone : la ressource relue jusqu'à disparaître.
type Wait struct {
	Kind   string   `json:"kind"`
	Get    string   `json:"get,omitempty"`
	FromID string   `json:"from_id,omitempty"`
	Target []string `json:"target,omitempty"`
}
