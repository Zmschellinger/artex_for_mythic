package notify

import (
	"context"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// This file pins down the generic webhook template's **capability
// boundary**.
//
// This is the only place in the package where a user-supplied string is
// evaluated as code, so what it can and cannot do must be spelled out and
// pinned by tests -- otherwise someone later casually adds a method to the
// template context or a readFile to the FuncMap, the capability surface
// silently grows, and the diff looks like nothing more than a harmless
// little function.

// TestTemplateContextHasNoMethods is the most important one.
//
// text/template invokes exported methods ({{.Foo}} fetches a field but can
// also call a method). So as soon as the template context can touch **any**
// type with exported methods, those methods are exposed to the template
// author. This feature's context is deliberately pure data (exported
// fields only, zero methods).
//
// If this fails: someone added a method to webhookTemplateData /
// webhookItem. Before deciding to allow it, think through whether that
// method can be used by a template to read something not meant to be
// exposed.
func TestTemplateContextHasNoMethods(t *testing.T) {
	for _, v := range []any{webhookTemplateData{}, webhookItem{}} {
		typ := reflect.TypeOf(v)
		if n := typ.NumMethod(); n != 0 {
			var names []string
			for i := 0; i < n; i++ {
				names = append(names, typ.Method(i).Name)
			}
			t.Fatalf("%s exposes %d methods (%s): text/template can invoke them, "+
				"which opens those methods' capabilities to the template author", typ.Name(), n, strings.Join(names, ", "))
		}
	}
}

// TestTemplateFuncsAreMinimal pins the set of functions exposed to
// templates.
//
// Every extra FuncMap entry is one more capability. Currently only
// json / jsons, which serialize values into JSON fragments -- no file
// reads, no requests, no command execution.
func TestTemplateFuncsAreMinimal(t *testing.T) {
	var got []string
	for name := range webhookTemplateFuncs {
		got = append(got, name)
	}
	sort.Strings(got)
	want := []string{"json", "jsons"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the template function set changed: got %v, want %v. Before adding a function, confirm it does not widen the capability surface "+
			"(no file reads or writes, no network requests, no command execution)", got, want)
	}
}

// TestTemplateCannotReachUnknownData covers out-of-bounds access in
// templates: reaching something nonexistent must fail rather than echo
// anything back; and the failure message must not carry internal data out.
func TestTemplateCannotReachUnknownData(t *testing.T) {
	_, err := renderWebhookBody(`{"x": {{.Environment}}, "y": {{.Env}}}`, singleMsg())
	if err == nil {
		t.Fatal("accessing a nonexistent field must error")
	}
	// The error must not contain the template context's real content
	// (finding title/summary).
	for _, leak := range []string{"SQL\U00006CE8\U00005165", "\U000053C2\U00006570 id"} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("the template error leaked message content %q: %v", leak, err)
		}
	}
}

// TestTemplateRenderFailsPermanently: a mis-written template is a config
// error; retrying cannot heal it. If classified retryable, one bad template
// wastes three rounds of backoff on every delivery.
func TestTemplateRenderFailsPermanently(t *testing.T) {
	cfg := map[string]any{
		"url":           "https://example.com/hook",
		"body_template": `{{.Items.`,
	}
	if err := (webhookChannel{}).Validate(cfg); err == nil {
		t.Fatal("a template syntax error must be caught at save time")
	}
	// Even when validation is bypassed and delivery happens directly, it
	// must be classified permanent rather than retried over and over.
	_, err := (webhookChannel{}).Send(context.Background(), cfg, singleMsg())
	if err == nil || !IsPermanent(err) {
		t.Fatalf("a bad template must be classified permanent, got %v", err)
	}
}

// TestTemplateCanOnlyProduceJSON covers the constraint "the rendered
// template result must be valid JSON". It incidentally blocks uses like
// "render plain text with the template to trigger some other protocol".
func TestTemplateCanOnlyProduceJSON(t *testing.T) {
	// A valid template passes.
	ok := map[string]any{"url": "https://example.com/hook", "body_template": `{"t":{{json .Title}}}`}
	if err := (webhookChannel{}).Validate(ok); err != nil {
		t.Fatalf("a valid template must pass validation: %v", err)
	}
	// When the render output is not JSON it must be rejected (not sent out
	// as-is).
	bad := map[string]any{"url": "http://127.0.0.1:1/hook", "body_template": `not json {{.Count}}`}
	_, err := (webhookChannel{}).Send(context.Background(), bad, singleMsg())
	if err == nil || !IsPermanent(err) {
		t.Fatalf("rendering non-JSON must be classified permanent, got %v", err)
	}
	if !strings.Contains(err.Error(), "valid JSON") {
		t.Errorf("the error must state it is a JSON problem, got %v", err)
	}
}
