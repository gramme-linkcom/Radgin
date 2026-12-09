package jupyter

import (
	"strings"
	"testing"
)

func TestNotebookRoundTrip(t *testing.T) {
	src := `{"cells":[{"cell_type":"markdown","metadata":{},"source":["# Title\n","text"]},{"cell_type":"code","execution_count":3,"metadata":{"tags":["x"]},"outputs":[{"name":"stdout","output_type":"stream","text":["hi\n"]}],"source":"print('hi')"}],"metadata":{"kernelspec":{"name":"python3"}},"nbformat":4,"nbformat_minor":5}`
	f, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Cells) != 2 || SourceText(f.Cells[0]["source"]) != "# Title\ntext" {
		t.Fatalf("cells %v", f.Cells)
	}
	o := DecodeOutput(f.Cells[1]["outputs"].([]any)[0].(map[string]any))
	if o.Text != "hi\n" {
		t.Fatalf("out %q", o.Text)
	}
	out := string(Encode(f.Raw, f.Cells))
	if !strings.Contains(out, `"tags": [`) || !strings.Contains(out, `"nbformat_minor": 5`) {
		t.Fatalf("encoded %s", out)
	}
	if got := SplitSource("a\nb\n"); len(got) != 2 || got[1] != "b\n" {
		t.Fatalf("split %v", got)
	}
	if CollapseCR("10%\r50%\r100%\ndone") != "100%\ndone" {
		t.Fatal(CollapseCR("10%\r50%\r100%\ndone"))
	}
}
