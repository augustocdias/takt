package coord

import (
	"path/filepath"
	"strings"
	"takt.now/takt/internal/model"
	"testing"
)

func TestShipProjectBuildSecrets(t *testing.T) {
	t.Setenv("TOKEN", "synthetic-build-secret")
	t.Setenv("RUNTIME", "synthetic-runtime-secret")
	for _, tc := range []struct {
		list        string
		ok, enabled bool
	}{
		{"", true, false}, {"build_secrets: [TOKEN]", true, true}, {"build_secrets: [MISSING]", false, false}, {"build_secrets: ['TOKEN,src=x']", false, false},
	} {
		root := filepath.Join(t.TempDir(), "app")
		gitRepoAt(t, root, map[string]string{"Dockerfile": "FROM alpine\n", "takt.yml": "secrets: [TOKEN,RUNTIME]\n" + tc.list + "\n"})
		j := model.Job{Command: "true", WorkDir: root}
		_, err := ShipProject(t.Context(), NewClient(t.TempDir()), nil, &j)
		if (err == nil) != tc.ok || (err != nil && !strings.Contains(err.Error(), "build_secrets")) {
			t.Fatalf("%q: %v", tc.list, err)
		}
		if tc.ok && ((j.Container.BuildSecrets["TOKEN"] == "TOKEN") != tc.enabled || j.Container.BuildSecrets["RUNTIME"] != "") {
			t.Fatalf("%q: unexpected build secret selection", tc.list)
		}
	}
}
