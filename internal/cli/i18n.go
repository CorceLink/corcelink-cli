package cli

import (
	"fmt"
	"os"
	"strings"
)

// Messages de la ligne de commande, en français et en anglais. Les résumés des commandes viennent de la
// spécification (français) ou de l'operationId (anglais).
var messages = map[string][2]string{
	// Aide
	"usage":          {"Usage :", "Usage:"},
	"commands":       {"Commandes :", "Commands:"},
	"groups":         {"Groupes :", "Groups:"},
	"options":        {"Options :", "Options:"},
	"global_options": {"Options générales :", "Global options:"},
	"arguments":      {"Arguments :", "Arguments:"},
	"example":        {"Exemple :", "Example:"},
	"permission":     {"Permission : %s", "Permission: %s"},
	"description":    {"Description :", "Description:"},
	"required":       {"obligatoire", "required"},
	"repeatable":     {"répétable", "repeatable"},
	"choices":        {"valeurs : %s", "values: %s"},
	"default":        {"par défaut : %s", "default: %s"},
	"nullable":       {"null pour vider", "null to clear"},
	"eg":             {"exemple : %s", "e.g. %s"},
	"n_commands":     {"%d commandes", "%d commands"},
	"root_usage":     {"corcelink <groupe> <ressource> <action> [arguments] [options]", "corcelink <group> <resource> <action> [arguments] [options]"},
	"h_file":         {"fichier", "file"},
	"h_duration":     {"durée", "duration"},
	"h_name":         {"nom", "name"},
	"more_help":      {"Aide d’une commande : corcelink <commande> --help", "Help for a command: corcelink <command> --help"},
	"root_intro": {"Ligne de commande de CorceLink : le cloud public, les VPS, les réseaux privés et le reste de votre compte, par l’API v1 (%s).",
		"CorceLink command line: the public cloud, VPS, private networks and the rest of your account, through API v1 (%s)."},
	"builtin":   {"Outils :", "Tools:"},
	"b_login":   {"Enregistrer une clé d’API (demandée sans l’afficher)", "Save an API key (asked without echo)"},
	"b_logout":  {"Oublier la clé d’API d’un profil", "Forget a profile’s API key"},
	"b_config":  {"Voir et régler la configuration (profils, adresse, langue, sortie)", "Show and change the configuration (profiles, endpoint, language, output)"},
	"b_api":     {"Appeler un chemin de l’API directement", "Call an API path directly"},
	"b_compl":   {"Script de complétion (bash, zsh, fish)", "Completion script (bash, zsh, fish)"},
	"b_version": {"Version de la ligne de commande et de l’API", "Command line and API versions"},
	"b_help":    {"Aide d’une commande", "Help for a command"},

	"o_output":       {"sortie : table (par défaut), json ou id", "output: table (default), json or id"},
	"o_profile":      {"profil de la configuration", "configuration profile"},
	"o_lang":         {"langue des messages : fr ou en", "message language: fr or en"},
	"o_yes":          {"ne pas demander de confirmation", "do not ask for confirmation"},
	"o_debug":        {"afficher chaque requête (jamais la clé)", "show each request (never the key)"},
	"o_data":         {"corps en JSON, @fichier ou - (entrée standard) ; les options le complètent", "body as JSON, @file or - (standard input); options are merged into it"},
	"o_wait":         {"attendre la fin : %s", "wait until done: %s"},
	"o_timeout":      {"délai de --wait (par défaut 10m)", "--wait timeout (default 10m)"},
	"o_all":          {"lire toutes les pages", "read all pages"},
	"o_fields":       {"colonnes du tableau, séparées par des virgules", "table columns, comma-separated"},
	"o_file":         {"fichier où écrire le document", "file to write the document to"},
	"wait_operation": {"opération terminée", "operation completed"},
	"wait_resource":  {"ressource prête", "resource ready"},
	"wait_target":    {"état %s", "status %s"},
	"wait_gone":      {"ressource supprimée", "resource deleted"},

	// Erreurs d'usage
	"unknown_command": {"commande inconnue : %s", "unknown command: %s"},
	"did_you_mean":    {"Vouliez-vous dire : %s ?", "Did you mean: %s?"},
	"unknown_option":  {"option inconnue : --%s", "unknown option: --%s"},
	"missing_value":   {"--%s attend une valeur", "--%s needs a value"},
	"bad_bool":        {"--%s : oui ou non (true, false) attendu, pas « %s »", "--%s: true or false expected, not “%s”"},
	"bad_int":         {"--%s : nombre entier attendu, pas « %s »", "--%s: integer expected, not “%s”"},
	"bad_number":      {"--%s : nombre attendu, pas « %s »", "--%s: number expected, not “%s”"},
	"bad_json":        {"--%s : JSON invalide (%s)", "--%s: invalid JSON (%s)"},
	"bad_map":         {"--%s : clé=valeur attendu, pas « %s »", "--%s: key=value expected, not “%s”"},
	"bad_data":        {"--data : un objet JSON est attendu (%s)", "--data: a JSON object is expected (%s)"},
	"missing_args":    {"argument manquant : %s", "missing argument: %s"},
	"too_many_args":   {"trop d’arguments : %s", "too many arguments: %s"},
	"bad_output":      {"--output : table, json ou id", "--output: table, json or id"},
	"bad_lang":        {"--lang : fr ou en", "--lang: fr or en"},
	"bad_timeout":     {"--timeout : une durée comme 90s, 10m ou 1h", "--timeout: a duration such as 90s, 10m or 1h"},
	"no_wait":         {"--wait : cette commande n’a rien à attendre", "--wait: this command has nothing to wait for"},
	"no_all":          {"--all : cette commande ne renvoie pas de pages", "--all: this command does not return pages"},
	"file_tty":        {"Le document n’est pas écrit dans le terminal : ajoutez --file <fichier>.", "The document is not written to the terminal: add --file <file>."},

	// Clé et configuration
	"no_key": {"Aucune clé d’API : lancez « corcelink login », ou donnez-la dans CORCELINK_API_KEY.",
		"No API key: run “corcelink login”, or set CORCELINK_API_KEY."},
	"key_prompt":   {"Clé d’API (elle ne s’affiche pas) : ", "API key (not echoed): "},
	"key_empty":    {"Aucune clé saisie.", "No key entered."},
	"key_checking": {"Vérification de la clé…", "Checking the key…"},
	"key_saved":    {"Clé enregistrée dans le profil « %s » (%s).", "Key saved in profile “%s” (%s)."},
	"key_refused":  {"Clé refusée par l’API : rien n’est enregistré.", "Key refused by the API: nothing saved."},
	"key_no_details": {"Clé reconnue. Sans la permission account:read, ses détails (permissions, projet, expiration) ne se lisent pas ici.",
		"Key recognised. Without the account:read scope, its details (scopes, project, expiry) cannot be read here."},
	"key_removed":    {"Clé du profil « %s » oubliée.", "Key of profile “%s” forgotten."},
	"key_none":       {"Le profil « %s » n’a pas de clé.", "Profile “%s” has no key."},
	"key_env_note":   {"CORCELINK_API_KEY est posée : elle passe avant la clé enregistrée.", "CORCELINK_API_KEY is set: it takes precedence over the saved key."},
	"cfg_file":       {"Fichier", "File"},
	"cfg_profile":    {"Profil", "Profile"},
	"cfg_profiles":   {"Profils", "Profiles"},
	"cfg_endpoint":   {"Adresse de l’API", "API endpoint"},
	"cfg_lang":       {"Langue", "Language"},
	"cfg_output":     {"Sortie", "Output"},
	"cfg_key":        {"Clé", "Key"},
	"cfg_key_env":    {"donnée par CORCELINK_API_KEY", "from CORCELINK_API_KEY"},
	"cfg_key_saved":  {"enregistrée", "saved"},
	"cfg_key_none":   {"aucune", "none"},
	"cfg_set":        {"« %s » réglé pour le profil « %s ».", "“%s” set for profile “%s”."},
	"cfg_unset":      {"« %s » remis par défaut pour le profil « %s ».", "“%s” reset to default for profile “%s”."},
	"cfg_use":        {"Profil par défaut : « %s ».", "Default profile: “%s”."},
	"cfg_bad_key":    {"réglage inconnu : %s (endpoint, lang, output)", "unknown setting: %s (endpoint, lang, output)"},
	"cfg_no_profile": {"profil inconnu : %s", "unknown profile: %s"},
	"cfg_usage": {"corcelink config show | set <endpoint|lang|output> <valeur> | unset <réglage> | use <profil>",
		"corcelink config show | set <endpoint|lang|output> <value> | unset <setting> | use <profile>"},
	"key_name":    {"Clé", "Key"},
	"key_scopes":  {"Permissions", "Scopes"},
	"key_project": {"Limitée au projet", "Limited to project"},
	"key_expires": {"Expire le", "Expires"},

	// Exécution
	"confirm":      {"%s %s ? Tapez « oui » pour confirmer : ", "%s %s? Type “yes” to confirm: "},
	"confirm_word": {"oui", "yes"},
	"cancelled":    {"Annulé : rien n’a été fait.", "Cancelled: nothing was done."},
	"need_yes":     {"%s : confirmation nécessaire. Ajoutez --yes pour confirmer sans question.", "%s: confirmation needed. Add --yes to confirm without a prompt."},
	"done":         {"Fait.", "Done."},
	"more_pages":   {"D’autres éléments suivent : --all pour tout lire, ou --cursor %s.", "More items follow: --all to read everything, or --cursor %s."},
	"waiting":      {"En attente : %s (%s)", "Waiting: %s (%s)"},
	"wait_timeout": {"Toujours %s après %s : la commande s’arrête d’attendre, le travail continue côté CorceLink.", "Still %s after %s: the command stops waiting, the work goes on at CorceLink."},
	"op_failed":    {"Opération %s en échec : %s", "Operation %s failed: %s"},
	"deleted":      {"Supprimé.", "Deleted."},
	"written":      {"%s écrit (%d octets).", "%s written (%d bytes)."},
	"api_error":    {"Erreur de l’API", "API error"},
	"request_id":   {"requête %s, à citer au support", "request %s, to quote to support"},
	"see":          {"voir %s", "see %s"},
	"net_error":    {"L’API ne répond pas (%s) : %s", "The API does not answer (%s): %s"},
	"yes":          {"oui", "yes"},
	"no":           {"non", "no"},
	"none":         {"aucun", "none"},
	"api_usage":    {"corcelink api <GET|POST|PUT|PATCH|DELETE> <chemin> [--data …] [--query clé=valeur …]", "corcelink api <GET|POST|PUT|PATCH|DELETE> <path> [--data …] [--query key=value …]"},
	"compl_usage":  {"corcelink completion <bash|zsh|fish>", "corcelink completion <bash|zsh|fish>"},
	"version_line": {"corcelink %s (API %s)", "corcelink %s (API %s)"},
}

// t traduit une clé dans la langue de la commande.
func (a *app) t(key string, args ...any) string {
	m, ok := messages[key]
	if !ok {
		return key
	}
	s := m[0]
	if a.lang == "en" {
		s = m[1]
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// detectLang : --lang, puis CORCELINK_LANG, puis la configuration, puis la langue du système (fr… ou en).
func detectLang(flag, cfg string, env func(string) string) string {
	for _, v := range []string{flag, env("CORCELINK_LANG"), cfg} {
		if v == "fr" || v == "en" {
			return v
		}
	}
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := env(k); v != "" {
			if strings.HasPrefix(strings.ToLower(v), "fr") {
				return "fr"
			}
			return "en"
		}
	}
	return "fr"
}

var _ = os.Getenv
