//go:build windows

// Package winassoc makes Radgin a choice for opening code files in Windows
// ("Open with" and Settings > Apps > Default apps). The setup and the app both
// use it.
package winassoc

import (
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"radgin/i18n"
)

// ---------------------------------------------------------------- opening code files with Radgin
//
// This makes Radgin appear in "Open with" and in Settings > Apps > Default
// apps (for the current user only: HKCU), with every file type it can edit.
// Windows 10 and 11 do not let a program make itself the default: the choice
// is kept in a key protected by a hash, and forging it would bypass what the
// user decided. So the setup registers Radgin and opens the settings page
// where the user picks it, once, for the types they want.

// Software is the registry key under HKCU that is used for real; a test
// passes another one so the real registrations stay as they are.
const Software = `Software`

const (
	progID     = "Radgin.File"
	appKeyName = "radgin.exe" // under Classes\Applications
)

// Exts are the file types Radgin edits; they are the ones offered.
var Exts = []string{
	".c", ".h", ".cpp", ".cc", ".cxx", ".hpp", ".hh", ".hxx",
	".py", ".pyw", ".ipynb", ".go", ".rs", ".java", ".kt", ".cs", ".csx",
	".js", ".mjs", ".cjs", ".jsx", ".ts", ".tsx",
	".json", ".jsonc", ".toml", ".yaml", ".yml", ".xml", ".html", ".htm", ".css", ".scss",
	".md", ".markdown", ".txt", ".log", ".csv", ".tsv", ".ini", ".cfg",
	".sh", ".bash", ".ps1", ".sql", ".lua", ".rb", ".php", ".swift",
	".gradle", ".csproj", ".sln", ".slnx", ".props", ".targets",
	".properties", ".jsonl", ".gd", ".xnfd", ".typ",
}

// notOffered are types that older versions registered but that are run, not
// edited: making an editor their default would stop double-click from running
// them, and taking Radgin back out would drag the user's own choice with it.
// Register and Remove clean them out of Radgin's lists.
var notOffered = []string{".bat", ".cmd"}

// forget takes one type out of Radgin's lists (the user's own choice for the
// type is not touched).
func forget(software, ext string) {
	cls := software + `\Classes\`
	for _, kv := range []struct{ path, name string }{
		{cls + ext + `\OpenWithProgids`, progID},
		{cls + `Applications\` + appKeyName + `\SupportedTypes`, ext},
		{software + `\Radgin\Capabilities\FileAssociations`, ext},
	} {
		if k, err := registry.OpenKey(registry.CURRENT_USER, kv.path, registry.SET_VALUE); err == nil {
			k.DeleteValue(kv.name)
			k.Close()
		}
	}
}

// Register makes Radgin a choice for Exts; exe is the program the files
// are opened with. It can be called again (a moved or updated exe).
func Register(software, exe string) error {
	open := `"` + exe + `" "%1"`
	set := func(path, name, value string) error {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
		return k.SetStringValue(name, value)
	}
	cls := software + `\Classes\`
	// the type Radgin gives its files
	for _, kv := range []struct{ path, name, value string }{
		{cls + progID, "", i18n.T("Radgin のファイル")},
		{cls + progID, "FriendlyTypeName", i18n.T("Radgin のファイル")},
		{cls + progID + `\DefaultIcon`, "", `"` + exe + `",0`},
		{cls + progID + `\shell\open`, "", i18n.T("Radgin で開く")},
		{cls + progID + `\shell\open\command`, "", open},
		// the program itself, for "Open with" lists
		{cls + `Applications\` + appKeyName, "FriendlyAppName", "Radgin"},
		{cls + `Applications\` + appKeyName + `\shell\open\command`, "", open},
		// what Settings > Default apps shows
		{software + `\Radgin\Capabilities`, "ApplicationName", "Radgin"},
		{software + `\Radgin\Capabilities`, "ApplicationDescription", i18n.T("コードエディタ Radgin")},
		{software + `\RegisteredApplications`, "Radgin", software + `\Radgin\Capabilities`},
	} {
		if err := set(kv.path, kv.name, kv.value); err != nil {
			return err
		}
	}
	for _, ext := range Exts {
		if err := set(cls+`Applications\`+appKeyName+`\SupportedTypes`, ext, ""); err != nil {
			return err
		}
		if err := set(software+`\Radgin\Capabilities\FileAssociations`, ext, progID); err != nil {
			return err
		}
		if err := set(cls+ext+`\OpenWithProgids`, progID, ""); err != nil {
			return err
		}
	}
	for _, ext := range notOffered {
		forget(software, ext)
	}
	notifyAssocChanged()
	return nil
}

// Remove takes Radgin out of the lists again (what the user chose as the
// default stays theirs: Windows falls back to another app by itself).
func Remove(software string) {
	cls := software + `\Classes\`
	for _, ext := range append(append([]string{}, Exts...), notOffered...) {
		if k, err := registry.OpenKey(registry.CURRENT_USER, cls+ext+`\OpenWithProgids`, registry.SET_VALUE); err == nil {
			k.DeleteValue(progID)
			k.Close()
		}
	}
	deleteTree(cls + progID)
	deleteTree(cls + `Applications\` + appKeyName)
	deleteTree(software + `\Radgin\Capabilities`)
	if k, err := registry.OpenKey(registry.CURRENT_USER, software+`\RegisteredApplications`, registry.SET_VALUE); err == nil {
		k.DeleteValue("Radgin")
		k.Close()
	}
	notifyAssocChanged()
}

// Registered reports whether Radgin has been registered for the types.
func Registered(software string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, software+`\Classes\`+progID, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

// deleteTree removes a key with all its subkeys (DeleteKey needs it empty).
func deleteTree(path string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return
	}
	names, _ := k.ReadSubKeyNames(-1)
	k.Close()
	for _, n := range names {
		deleteTree(path + `\` + n)
	}
	registry.DeleteKey(registry.CURRENT_USER, path)
}

var procSHChangeNotify = windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify")

// notifyAssocChanged tells Explorer to read the file types again.
func notifyAssocChanged() {
	const shcneAssocChanged, shcnfIDList = 0x08000000, 0
	procSHChangeNotify.Call(shcneAssocChanged, shcnfIDList, 0, 0)
}

// OpenDefaultApps shows Windows' page where the user picks Radgin for the
// file types it offers.
func OpenDefaultApps() {
	u, _ := windows.UTF16PtrFromString("ms-settings:defaultapps?registeredAppUser=Radgin")
	windows.ShellExecute(0, nil, u, nil, nil, windows.SW_SHOWNORMAL)
}
