//go:build linux

package app

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"nextbox/internal/config"
)

func TestRuleSetURLStructuredErrorsKeepUsableResource(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"bom-html", "\ufeff<!DOCTYPE html><html><body>service unavailable</body></html>"},
		{"json-api-error", `{"message":"service unavailable"}`},
		{"json-unknown-field", `{"invalid_field":true}`},
		{"json-invalid-rule", `{"version":2,"rules":[{"invalid_field":true}]}`},
		{"json-array", `["203.0.113.81/32"]`},
		{"json-malformed", `{"version":2`},
		{"json-line-comment-error", "// upstream error\n" + `{"message":"service unavailable"}`},
		{"line-comment-html-error", "// upstream error\n<!DOCTYPE html><html><body>service unavailable</body></html>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := ruleSetValidationApp(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Write([]byte(tc.body))
			}))
			defer server.Close()
			if err := os.MkdirAll(a.ruleSetDir(), 0700); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(a.ruleSetDir(), config.URLRuleSetTag(server.URL)+".srs")
			before := ruleSetValidationBody(t, a, "srs", "203.0.113.80/32")
			if err := os.WriteFile(dest, before, 0600); err != nil {
				t.Fatal(err)
			}
			if err := a.CheckRuleSetURL(server.URL); err == nil {
				t.Error("structured error response was accepted as a plain rule list")
			}
			if after := ruleSetValidationRead(t, dest); !bytes.Equal(before, after) {
				t.Error("invalid source replaced the usable binary resource")
			}
			for _, suffix := range []string{".src", ".compiled", ".src.download"} {
				if _, err := os.Stat(dest + suffix); !os.IsNotExist(err) {
					t.Errorf("temporary resource %s remains: %v", suffix, err)
				}
			}
		})
	}
}

func TestRuleSetURLNormalizesTextSources(t *testing.T) {
	for _, tc := range []struct{ name, format, prefix string }{
		{"bom-source-json", "source-json", "\ufeff"},
		{"bom-source-json-line-comment", "source-json", "\ufeff// source comment\n"},
		{"bom-source-json-block-comment", "source-json", "\ufeff/* source comment */\n"},
		{"bom-source-json-mixed-comments", "source-json", "\ufeff// first comment\n /* second comment */ // third comment\n"},
		{"bom-clash", "clash", "\ufeff"},
		{"bom-plain", "plain", "\ufeff"},
		{"clash-line-comment", "clash", "// source comment\n"},
		{"plain-line-comment", "plain", "// source comment\n"},
		{"bom-clash-line-comment", "clash", "\ufeff// source comment\n"},
		{"bom-plain-line-comment", "plain", "\ufeff// source comment\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := ruleSetValidationApp(t)
			body := append([]byte(tc.prefix), ruleSetValidationBody(t, a, tc.format, "203.0.113.80/32")...)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Write(body)
			}))
			defer server.Close()
			if err := a.CheckRuleSetURL(server.URL); err != nil {
				t.Fatal("valid text source was rejected: ", err)
			}
			dest := filepath.Join(a.ruleSetDir(), config.URLRuleSetTag(server.URL)+".srs")
			want := ruleSetValidationBody(t, a, "srs", "203.0.113.80/32")
			if got := ruleSetValidationRead(t, dest); !bytes.Equal(want, got) {
				t.Fatal("text source compiled into different rules")
			}
		})
	}
}
