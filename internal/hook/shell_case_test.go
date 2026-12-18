package hook

import "testing"

func TestCasePatternsAreNeverRewrittenAsCommands(t *testing.T) {
	src := `case "$name" in
  chromium|chrome) printf '%s\n' "$name" ;;
  (playwright) printf '%s\n' testing ;&
  (cargo) printf '%s\n' checked ;;&
  *) : ;;
esac`
	if got := Check(src, nil); got != nil {
		t.Fatalf("case pattern counted as work: %+v", got)
	}

	src = `case "$name" in
  (chromium|chrome) case "$mode" in
    test) cargo test ;;
    *) : ;;
  esac ;;
esac`
	got := Check(src, nil)
	if got == nil || got.Run != "cargo test" {
		t.Fatalf("real command inside a nested case: %+v", got)
	}
}
