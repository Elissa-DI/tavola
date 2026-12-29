package email

import (
	"strings"
	"sync"
	"testing"
)

func TestSetBrand(t *testing.T) {
	b := NewBuilder(Brand{Name: "One"})
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(2)
		go func() { defer wg.Done(); _ = b.Render(b.Heading("x")) }()
		go func() { defer wg.Done(); b.SetBrand(Brand{Name: "Two"}) }()
	}
	wg.Wait()

	b.SetBrand(Brand{Name: `<script>x</script>`, TagLine: `"><img>`, Website: "javascript:alert(1)", SupportEmail: `a"b@x.co`})
	out := b.Render(b.Heading("Hello"))
	for _, bad := range []string{"<script>", "<img>", "javascript:", `a"b@x.co`} {
		if strings.Contains(out, bad) {
			t.Errorf("the brand reached the email unescaped: %q", bad)
		}
	}
	b.SetBrand(Brand{Name: "Three", Website: "https://tavola.example"})
	if out := b.Render(""); !strings.Contains(out, "https://tavola.example") || !strings.Contains(out, "Three") {
		t.Error("the new brand is not used")
	}
}
