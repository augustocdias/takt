package accounts

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Re-enter this test binary in place of each provider's CLI. No real account,
// auth file, browser, shell, or upstream service participates in these tests.
func TestMain(m *testing.M) {
	mode := os.Getenv("TAKT_TEST_USAGE_MODE")
	if mode == "" || os.Getenv("TAKT_ACCOUNT_PROBE") != "1" {
		os.Exit(m.Run())
	}
	switch mode {
	case "codex":
		if strings.Join(os.Args[1:], " ") != "-s read-only -a on-request app-server" {
			os.Exit(1)
		}
		scan := bufio.NewScanner(os.Stdin)
		for _, method := range []string{"initialize", "initialized", "account/rateLimits/read"} {
			var msg struct {
				Method string
				ID     int
			}
			if !scan.Scan() || json.Unmarshal(scan.Bytes(), &msg) != nil || msg.Method != method {
				os.Exit(2)
			}
			switch method {
			case "initialize":
				fmt.Println(`{"id":1,"result":{"ok":true}}`)
			case "account/rateLimits/read":
				fmt.Println(`{"method":"notice","params":{"text":"hidden"}}`)
				fmt.Printf(`{"id":2,"result":{"rateLimits":{"planType":"pro","primary":{"usedPercent":35.1,"windowDurationMins":300,"resetsAt":%d},"secondary":{"usedPercent":50,"windowDurationMins":10080}}}}`+"\n", time.Now().Add(time.Hour).Unix())
			}
		}
	case "grok":
		if strings.Join(os.Args[1:], " ") != "usage --json" {
			os.Exit(1)
		}
		fmt.Printf(`{"status":"ok","period":"session","usedPercent":0,"resetsAt":"%s"}`, stamp(time.Now().Add(time.Hour)))
	case "agy":
		if strings.Join(os.Args[1:], " ") == "login --status" {
			os.Exit(0)
		}
		if strings.Join(os.Args[1:], " ") != "usage --json" {
			os.Exit(1)
		}
		fmt.Printf(`{"groups":[{"displayName":"Gemini","buckets":[{"window":"5h","remainingFraction":0.25,"resetTime":"%s"}]}]}`, stamp(time.Now().Add(time.Hour)))
	case "fail":
		fmt.Fprintln(os.Stderr, "private@example.com")
		os.Exit(3)
	case "stall":
		time.Sleep(10 * time.Second)
	case "huge":
		fmt.Print(strings.Repeat("x", 2<<20))
	default:
		os.Exit(2)
	}
	os.Exit(0)
}

func TestProviderCLI(t *testing.T) {
	for _, id := range []string{"codex", "agy", "grok"} {
		t.Run(id, func(t *testing.T) {
			s := sandbox(t)
			bin, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("TAKT_TEST_USAGE_MODE", id)
			if _, err := Add(id, "work", "", bin); err != nil {
				t.Fatal(err)
			}
			change(t, "use", id, "work")
			argv := []string{id, "--some-flag"}
			if apply(t, argv) != "work" || argv[0] != bin || argv[1] != "--some-flag" {
				t.Fatal("account-specific launcher failed")
			}
			v := list(t, id, true)
			got := v.Accounts[1]
			if got.Stale || len(got.Windows) == 0 || got.Windows[0].Name != "Session" || got.Windows[0].Reset == "" {
				t.Fatal(got)
			}
			if id == "codex" && (got.Plan != "pro" || got.Windows[0].Used != 35.1 || len(got.Windows) != 2 || got.Windows[1].Name != "Weekly") {
				t.Fatal(got)
			}
			if id == "agy" && got.Windows[0].Used != 75 {
				t.Fatal(got)
			}
			t.Setenv("TAKT_TEST_USAGE_MODE", "fail")
			if list(t, id, false).Accounts[1].Stale {
				t.Fatal("did not reuse fresh sample")
			}
			failed := list(t, id, true)
			if !failed.Accounts[1].Stale || len(failed.Accounts[1].Windows) == 0 {
				t.Fatal("failed probe didn't retain stale values")
			}
			b, err := json.Marshal(failed)
			if err != nil || strings.Contains(string(b), "private@") || strings.Contains(string(b), "hidden") || strings.Contains(string(b), s.home) || strings.Contains(string(b), filepath.Base(bin)) {
				t.Fatal("leaked probe data")
			}
			t.Setenv("TAKT_TEST_USAGE_MODE", "stall")
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			a, _ := lookup(id)
			start := time.Now()
			if _, err := s.probe(ctx, a, profile{Bin: bin}); err == nil || time.Since(start) > 3*time.Second {
				t.Fatal("failed to expire probe")
			}
		})
	}
}

func TestCodexBucketsAndSpend(t *testing.T) {
	v, err := codexLimits([]byte(`{"rateLimits":{"planType":"plus","primary":{"usedPercent":80},"individualLimit":{"limit":5,"used":2}},"rateLimitsByLimitId":{"codex":{"primary":{"usedPercent":25}},"special":{"primary":{"usedPercent":100}}}}`))
	if err != nil || !v.clean() || v.Plan != "plus" || len(v.Windows) != 2 || v.Windows[0].Used != 25 || v.Windows[1].Used != 40 {
		t.Fatal(v, err)
	}
	for _, sample := range []string{`{"rateLimits":{"primary":{"windowDurationMins":300}}}`, `{"rateLimits":{"primary":{"usedPercent":"45"}}}`, `{"error":"private"}`} {
		if u, e := codexLimits([]byte(sample)); e == nil && u.clean() {
			t.Fatal("accepted unusable sample")
		}
	}
}

func TestAntigravityEnvelopeAndMissingData(t *testing.T) {
	v, err := antigravity([]byte(`{"status":"SUCCESS","command":{"data":{"groups":[{"buckets":[{"id":"gemini-weekly","remaining_fraction":0.5,"reset_time":"2030-01-02T03:04:05Z"},{"id":"3p-weekly","remaining_fraction":0},{"id":"disabled","disabled":true,"remaining_fraction":0},{"id":"no-data","resetTime":"2030-01-01T10:00:00Z"}]}]}}}`))
	if err != nil || !v.clean() || len(v.Windows) != 2 || v.Windows[0].Name != "Weekly" || v.Windows[0].Used != 50 || v.Windows[1].Name != "Claude/GPT Weekly" || v.Windows[1].Used != 100 {
		t.Fatal(v, err)
	}
	if _, err := antigravity([]byte(`{"status":"ERROR"}`)); err == nil {
		t.Fatal("accepted error response")
	}
}

func TestNoAutomaticSwitchOnScopedLimitOrUnknownQuota(t *testing.T) {
	v := Provider{Active: "main", Auto: true, Accounts: []Account{
		{ID: "main", Usage: Usage{Windows: []Window{{Name: "Model A", Used: 100, Reset: "2030-01-02T03:04:05Z"}}}},
		{ID: "other", Usage: Usage{Windows: []Window{{Name: "Session", Used: 10, Reset: "2030-01-02T03:04:05Z"}}}},
	}}
	if v.choose() != "main" {
		t.Fatal("switched for one model only")
	}
	v.Accounts[0].Windows[0].Name = "Session"
	v.Accounts[1].Windows[0].Reset = ""
	if v.choose() != "main" {
		t.Fatal("switched to unknown quota")
	}
}

func TestFirstFailureIsCachedAndExplicitRefreshRetries(t *testing.T) {
	sandbox(t)
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Add("codex", "work", "", bin); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TAKT_TEST_USAGE_MODE", "fail")
	if a := list(t, "codex", false).Accounts[1]; !a.Stale || len(a.Windows) != 0 || a.Warning == "" {
		t.Fatal(a)
	}
	t.Setenv("TAKT_TEST_USAGE_MODE", "codex")
	if a := list(t, "codex", false).Accounts[1]; !a.Stale || len(a.Windows) != 0 {
		t.Fatal("immediately retried a failed probe")
	}
	if a := list(t, "codex", true).Accounts[1]; a.Stale || len(a.Windows) == 0 || a.Warning != "" {
		t.Fatal("refresh didn't recover")
	}
}

func TestCodexCreditBalance(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`{"balance":"0.00","hasCredits":false}`, "0 credits left"},
		{`{"balance":12.75}`, "12 credits left"},
		{`{"balance":"1234567.9"}`, "1,234,567 credits left"},
		{`{"balance":null}`, ""}, {`{"balance":"bad"}`, ""}, {`{"balance":-2}`, ""}, {`{"balance":0,"unlimited":true}`, ""},
	} {
		u, err := codexLimits([]byte(`{"rateLimits":{"credits":` + tc.input + `},"rateLimitsByLimitId":{"codex":{}}}`))
		if err != nil || u.String() != tc.want || u.clean() != (tc.want != "") {
			t.Errorf("%s: %v %v", tc.input, u, err)
		}
	}
}

func TestGrokPausedWindow(t *testing.T) {
	for _, b := range []string{`{"status":"ok"}`, `{"status":"paused","usedPercent":0}`, `{"status":"ok","usedPercent":101}`} {
		if _, err := grokLimits([]byte(b)); err == nil {
			t.Fatal(b)
		}
	}
	var r usageRecord
	if err := json.Unmarshal([]byte(`{"usageStatusText":"Limits paused","limits":[{"title":"Weekly","percent":0}]}`), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.meter().Windows) != 0 {
		t.Fatal("unmeasured zero")
	}
	r.UsageStatusText = ""
	if len(r.meter().Windows) != 1 {
		t.Fatal("missing measured zero")
	}
}

func TestExplicitAccount(t *testing.T) {
	s := sandbox(t)
	home := filepath.Join(s.home, "alternate")
	if err := os.Mkdir(home, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Add("codex", "work", home, ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", "inherited")
	t.Setenv("CODEX_ACCESS_TOKEN", "test")
	t.Setenv("OPENAI_API_KEY", "test")
	argv := []string{"codex"}
	if id, err := ApplyProfile(argv, "work"); err != nil || id != "work" || os.Getenv("CODEX_HOME") != home || os.Getenv("CODEX_ACCESS_TOKEN") != "" {
		t.Fatal(id, err)
	}
	a, _ := lookup("codex")
	if r, err := s.load(a); err != nil || r.Active != "primary" {
		t.Fatal("selection persisted", err)
	}
	if _, err := ApplyProfile(argv, "removed"); err == nil {
		t.Fatal("accepted removed account")
	}
}

func TestClaudeUltra(t *testing.T) {
	sandbox(t)
	for _, plan := range []string{"Max 5x", "Max 20x"} {
		if _, err := Record("claude", "primary", []byte(`{"plan":"`+plan+`","credits":0}`)); err != nil {
			t.Fatal(err)
		}
		want := plan
		if plan == "Max 20x" {
			want = "Ultra"
		}
		if got := list(t, "claude", false).Accounts[0].Plan; got != want {
			t.Fatal(got)
		}
	}
}
