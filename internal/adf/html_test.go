package adf

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestHTML(t *testing.T) {
	for name, c := range map[string]struct{ blocks, want string }{
		"formatting": {para, `<p>Fix the <strong>rated</strong> plate, see <a href="https://example.com/d" target="_blank" rel="noopener">the drawing</a></p>`},
		"escaped":    {`{"type":"paragraph","content":[{"type":"text","text":"a <script> & b","marks":[{"type":"link","attrs":{"href":"javascript:alert(1)"}}]}]}`, `<p>a &lt;script&gt; &amp; b</p>`},
		"address":    {`{"type":"paragraph","content":[{"type":"text","text":"x","marks":[{"type":"link","attrs":{"href":"https://a.b/\"onclick=\"y"}}]}]}`, `<p><a href="https://a.b/&#34;onclick=&#34;y" target="_blank" rel="noopener">x</a></p>`},
		"list":       {`{"type":"orderedList","attrs":{"order":3},"content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"c"}]}]}]}`, `<ol start="3"><li><p>c</p></li></ol>`},
		"image":      {image, `<span class="muted">[image or file, see it in Jira]</span>`},
		"empty":      {`{"type":"paragraph"}`, ""},
	} {
		if got := string(HTML(doc(c.blocks))); got != c.want {
			t.Errorf("%s: got %s\nwant %s", name, got, c.want)
		}
	}
	if got := string(HTML(doc(tasks))); strings.Count(got, "☐") != 1 || strings.Count(got, "☑") != 1 {
		t.Errorf("checklist = %s", got)
	}
	if HTML(nil) != "" || HTML(json.RawMessage(`"a<b"`)) != "a&lt;b" {
		t.Error("nothing, and plain text")
	}
}
