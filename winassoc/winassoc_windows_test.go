//go:build windows

package winassoc

import (
	"testing"

	"golang.org/x/sys/windows/registry"
)

// the test uses its own key, so Radgin's real registrations are not touched
const testSoftware = `Software\RadginAssocTest`

func TestRegisterAndRemove(t *testing.T) {
	defer deleteTree(testSoftware)
	if Registered(testSoftware) {
		t.Fatal("registered before the test")
	}
	exe := `C:\Programs\Radgin\radgin.exe`
	if err := Register(testSoftware, exe); err != nil {
		t.Fatal(err)
	}
	if !Registered(testSoftware) {
		t.Fatal("not registered")
	}
	get := func(path, name string) string {
		k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
		if err != nil {
			return "<" + err.Error() + ">"
		}
		defer k.Close()
		v, _, _ := k.GetStringValue(name)
		return v
	}
	if got := get(testSoftware+`\Classes\Radgin.File\shell\open\command`, ""); got != `"`+exe+`" "%1"` {
		t.Errorf("open command: %q", got)
	}
	if got := get(testSoftware+`\Radgin\Capabilities\FileAssociations`, ".cpp"); got != progID {
		t.Errorf(".cpp is %q", got)
	}
	if got := get(testSoftware+`\RegisteredApplications`, "Radgin"); got != testSoftware+`\Radgin\Capabilities` {
		t.Errorf("registered application: %q", got)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, testSoftware+`\Classes\.py\OpenWithProgids`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatalf(".py OpenWithProgids: %v", err)
	}
	if _, _, err := k.GetStringValue(progID); err != nil {
		t.Errorf(".py does not list Radgin: %v", err)
	}
	k.Close()

	// again with another path: it is overwritten, not doubled
	if err := Register(testSoftware, `D:\Radgin\radgin.exe`); err != nil {
		t.Fatal(err)
	}
	if got := get(testSoftware+`\Classes\Radgin.File\shell\open\command`, ""); got != `"D:\Radgin\radgin.exe" "%1"` {
		t.Errorf("second registration: %q", got)
	}

	Remove(testSoftware)
	if Registered(testSoftware) {
		t.Error("still registered")
	}
	if got := get(testSoftware+`\RegisteredApplications`, "Radgin"); got != "" && got[0] != '<' {
		t.Errorf("registered application stays: %q", got)
	}
	if _, err := registry.OpenKey(registry.CURRENT_USER, testSoftware+`\Classes\Applications\radgin.exe`, registry.QUERY_VALUE); err == nil {
		t.Error("the application key stays")
	}
}

// TestExtsHaveNoDuplicates keeps the list clean and holds the types that
// were added on request.
func TestExtsHaveNoDuplicates(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range Exts {
		if seen[e] {
			t.Errorf("%s is listed twice", e)
		}
		seen[e] = true
	}
	for _, e := range []string{".py", ".js", ".ts", ".css", ".yml", ".properties", ".jsonl", ".gd", ".xnfd"} {
		if !seen[e] {
			t.Errorf("%s is not offered", e)
		}
	}
	for _, e := range notOffered {
		if seen[e] {
			t.Errorf("%s is run, not edited: it must not be offered", e)
		}
	}
}

// TestRegisterCleansNotOffered: a registration made by an older version that
// listed .bat is cleaned by the next Register, and the user's own keys under
// the type stay.
func TestRegisterCleansNotOffered(t *testing.T) {
	defer deleteTree(testSoftware)
	k, _, err := registry.CreateKey(registry.CURRENT_USER, testSoftware+`\Classes\.bat\OpenWithProgids`, registry.SET_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	k.SetStringValue(progID, "")
	k.SetStringValue("batfile", "")
	k.Close()
	if err := Register(testSoftware, `C:\Programs\Radgin\radgin.exe`); err != nil {
		t.Fatal(err)
	}
	k, err = registry.OpenKey(registry.CURRENT_USER, testSoftware+`\Classes\.bat\OpenWithProgids`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if _, _, err := k.GetStringValue(progID); err == nil {
		t.Error(".bat still lists Radgin")
	}
	if _, _, err := k.GetStringValue("batfile"); err != nil {
		t.Errorf("another entry was removed: %v", err)
	}
}
