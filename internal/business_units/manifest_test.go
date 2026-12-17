package business_units //nolint:revive // Public package name matches the established resource domain.

import (
	"strings"
	"testing"

	qerrors "github.com/qlustered/qctl/internal/errors"
	"gopkg.in/yaml.v3"
)

func TestParseManifestTrimsCodeAndName(t *testing.T) {
	m, err := ParseManifest([]byte("apiVersion: qluster.ai/v1\nkind: BusinessUnit\nmetadata: {code: ' MAR '}\nspec: {name: \"Marine \\t\"}\n"))
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	if m.Metadata.Code != "MAR" || m.Spec.Name != "Marine" {
		t.Errorf("manifest = %+v", m)
	}
}

func TestParseManifestRefusesWithExit2(t *testing.T) {
	long := strings.Repeat("x", 65)
	cases := map[string]string{
		"unknown spec key":     "metadata: {code: MAR}\nspec: {name: Marine, owner: ops}\n",
		"unknown metadata key": "metadata: {code: MAR, name: marine}\nspec: {name: Marine}\n",
		"unknown status key":   "metadata: {code: MAR}\nspec: {name: Marine}\nstatus: {state: active}\n",
		"blank code":           "metadata: {code: '  '}\nspec: {name: Marine}\n",
		"missing name":         "metadata: {code: MAR}\nspec: {}\n",
		"code too long":        "metadata: {code: " + long + "}\nspec: {name: Marine}\n",
		"name too long":        "metadata: {code: MAR}\nspec: {name: " + strings.Repeat("y", 256) + "}\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseManifest([]byte("apiVersion: qluster.ai/v1\nkind: BusinessUnit\n" + body))
			if got := qerrors.GetExitCode(err); got != qerrors.ExitBadUsage {
				t.Errorf("exit = %d, want %d (err = %v)", got, qerrors.ExitBadUsage, err)
			}
		})
	}
}

func TestCheckLimitsCountCharacters(t *testing.T) {
	if _, err := CheckCode("<code>", strings.Repeat("é", 64)); err != nil {
		t.Errorf("64 two-byte characters refused: %v", err)
	}
	if _, err := CheckName("--name", strings.Repeat("é", 255)); err != nil {
		t.Errorf("255 two-byte characters refused: %v", err)
	}
}

// What `get business-units <code> -o yaml` prints parses back to the same
// code and name, status included.
func TestFromAPIParsesBack(t *testing.T) {
	unit := testUnit(4, "MAR", "Marine")
	out, err := yaml.Marshal(FromAPI(&unit))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	m, err := ParseManifest(out)
	if err != nil {
		t.Fatalf("ParseManifest:\n%s\n%v", out, err)
	}
	if m.Metadata.Code != "MAR" || m.Spec.Name != "Marine" || m.Status == nil || m.Status.ID != unit.ID {
		t.Errorf("manifest = %+v", m)
	}
}

func TestPrepare(t *testing.T) {
	cases := []struct {
		name, code, newName, body string
		create                    bool
		changes                   int
	}{
		{"absent unit is created", "NEW", "Newco", `{"code":"NEW","name":"Newco"}`, true, 2},
		{"another name renames", "MAR", "Marine and Energy", `{"name":"Marine and Energy"}`, false, 1},
		{"same name changes nothing", "MAR", "Marine", `{"name":"Marine"}`, false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, mock := newTestClient(t)
			serveUnits(mock, fiveUnits(), 1000, true)
			p, err := c.Prepare("token", &Manifest{Metadata: Metadata{Code: tc.code}, Spec: Spec{Name: tc.newName}})
			if err != nil {
				t.Fatalf("Prepare: %v", err)
			}
			if p.Create() != tc.create || len(p.Changes) != tc.changes {
				t.Errorf("plan = %+v, want create=%v and %d changes", p, tc.create, tc.changes)
			}
			body, err := p.RequestJSON()
			if err != nil || string(body) != tc.body {
				t.Errorf("request body = %s, %v; want %s", body, err, tc.body)
			}
		})
	}
}
