package agent

// User-facing output language (display language) selection. The agent package's
// prompts are English (the "brain", section [A]); langDirective pins everything
// the user sees to English as well. The settings hook below is retained for
// compatibility with the server wiring (settings KV / ARTEX_LANG); the built-in
// directive no longer branches on it.

// OutputLanguage is a hook the server wires up to return the output language
// code chosen from settings ("en"/"ko"/"zh"/"es"/"ja"; ARTEX_LANG in config, or
// the runtime settings KV). nil or an empty value falls back to the default
// below. Injected by the server the same way as PromptOverride.
var OutputLanguage func() string

// The default output language when the server has not wired the hook (e.g. the
// agent package tested standalone). Retained for the settings surface; the
// English langDirective applies regardless of the resolved code.
const defaultOutputLang = "ko"

// SupportedOutputLangs is the list of output language codes one can switch among.
var SupportedOutputLangs = []string{"en", "ko", "zh", "es", "ja"}

// normalizeLang narrows out-of-list codes to the default.
func normalizeLang(code string) string {
	for _, c := range SupportedOutputLangs {
		if c == code {
			return code
		}
	}
	return defaultOutputLang
}

// resolveOutputLang returns the output language code currently in effect. It
// consults the server-wired hook first, then falls back to the default.
func resolveOutputLang() string {
	if OutputLanguage != nil {
		if code := OutputLanguage(); code != "" {
			return normalizeLang(code)
		}
	}
	return defaultOutputLang
}
