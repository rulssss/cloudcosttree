package export

import (
	"strings"
	"testing"
	"time"
)

// TestRenderPRCommentIncludesMarker confirms every pr-comment export starts
// with PRCommentMarker — the hidden HTML comment GitLab/Azure Pipelines/
// Bitbucket CI snippets grep for to find and update their own previous
// note/thread instead of posting a new one on every run (see
// PRCommentMarker's doc comment for why GitHub doesn't need this).
func TestRenderPRCommentIncludesMarker(t *testing.T) {
	doc := Document{
		Title:       "CloudCostTree Report",
		GeneratedAt: time.Now(),
		Summary:     []KV{{Key: "Total", Value: "$100.00/mo"}},
	}

	var buf strings.Builder
	if err := renderPRComment(doc, &buf); err != nil {
		t.Fatalf("renderPRComment: %v", err)
	}

	out := buf.String()
	if !strings.HasPrefix(out, PRCommentMarker+"\n") {
		t.Errorf("output does not start with the marker; got first line %q", strings.SplitN(out, "\n", 2)[0])
	}
}

// TestRenderMarkdownAndPRCommentAreEnglish pins the generated-at header and
// footer in English: they used to read "Generado: ..." / "Generado por
// CloudCostTree" inside otherwise-English Markdown and PR comments.
func TestRenderMarkdownAndPRCommentAreEnglish(t *testing.T) {
	doc := Document{Title: "CloudCostTree Report", GeneratedAt: time.Now()}
	for name, render := range map[string]func(Document, *strings.Builder) error{
		"markdown":   func(d Document, b *strings.Builder) error { return renderMarkdown(d, b) },
		"pr-comment": func(d Document, b *strings.Builder) error { return renderPRComment(d, b) },
	} {
		var buf strings.Builder
		if err := render(doc, &buf); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out := buf.String()
		if strings.Contains(out, "Generado") {
			t.Errorf("%s output still has Spanish text:\n%s", name, out)
		}
		if !strings.Contains(out, "Generated: ") {
			t.Errorf("%s output has no English generated-at line:\n%s", name, out)
		}
	}
}
