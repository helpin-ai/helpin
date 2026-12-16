package linkpreview

import (
	"testing"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestImprovementPageIsNotAConversation(t *testing.T) {
	const id = "00000000-0000-4000-8000-000000000033"
	for _, query := range []string{"", "view=following", "replay=1", "item=" + id} {
		target := Resolve("/w/demo/support/improvements", query)
		if target.Kind != "" || target.ID != "" || len(target.Query) != 0 || target.Module != model.ModuleSupport || target.Fallback.Title != "Support Improvements in Helpin" || target.Fallback.Description != "Review ways to improve AI answers and handoffs." {
			t.Fatalf("unexpected improvement identity for %q: %+v", query, target)
		}
	}
	if c := Resolve("/w/demo/support/"+id, ""); c.Kind != "conversation" || c.ID != id {
		t.Fatalf("original conversation route changed: %+v", c)
	}
}
