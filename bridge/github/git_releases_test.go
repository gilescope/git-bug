package github

import (
	"reflect"
	"testing"
)

func TestParseTags(t *testing.T) {
	in := "" +
		"96c7a111a3cb075b5ce485f709c3eb82da121a50\trefs/tags/v0.8.1^{}\n" + // peeled annotated
		"aaa0000000000000000000000000000000000000\trefs/tags/v0.8.1\n" + // its tag object
		"72d6f301e7b9579a1c11e9b876223b4fb394995f\trefs/tags/v0.9.0\n" + // lightweight
		"23be684a05ff850d46649a600a35c5799a99d8c0\trefs/tags/v0.9.0^{}\n" + // peeled
		// noise that must be skipped:
		"cafebabe\trefs/heads/trunk\n" + // a branch
		"deadbeef\trefs/pull/5/head\n" + // a PR ref
		"no-tab-line\n" // malformed

	got := parseTags(in)
	want := []string{"v0.8.1", "v0.9.0"} // de-duped (peels collapsed), sorted
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseTags = %v, want %v", got, want)
	}

	if r := parseTags(""); len(r) != 0 {
		t.Errorf("empty input → %v, want empty", r)
	}
}
