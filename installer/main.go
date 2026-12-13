//go:build windows

// Command setup is Radgin's installer and uninstaller in one exe.
//
// Run as RadginSetup.exe it installs for the current user (no admin rights):
// the app goes to %LOCALAPPDATA%\Programs\Radgin, a Start menu shortcut (and,
// if wanted, one on the desktop) is made, and the app is listed in Windows'
// "Installed apps" with this exe copied in as uninstall.exe.
//
// Run as uninstall.exe (or with /uninstall) it removes everything Radgin
// left on the PC: the app folder, the shortcuts, the "Installed apps" entry,
// and — unless the user keeps them — the settings and saved problems
// (%APPDATA%\radgin), caches (%LOCALAPPDATA%\radgin) and temporary files.
//
// /silent skips the questions (install: no desktop shortcut; uninstall:
// removes the data too).
package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"radgin/winassoc"
)

//go:embed payload/radgin.exe
var payload []byte

var version = "dev" // set by the build (-X main.version=...)

const (
	appName = "Radgin"
	exeName = "radgin.exe"
	uninKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\Radgin`
)

var silent, launch, auto bool

const setupName = "RadginSetup.exe" // the copy kept in the app folder (uninstall, update)

func main() {
	initLanguage()
	uninstall := strings.EqualFold(filepath.Base(os.Args[0]), "uninstall.exe")
	update := false
	for _, a := range os.Args[1:] {
		switch strings.ToLower(a) {
		case "/uninstall", "-uninstall":
			uninstall = true
		case "/update", "-update":
			update = true
		case "/launch":
			launch = true
		case "/auto": // from the app: say nothing unless there is an update
			auto = true
		case "/silent", "-silent", "/s":
			silent = true
		}
	}
	var err error
	switch {
	case uninstall:
		err = doUninstall()
	case update:
		err = doUpdate()
	default:
		err = doInstall()
	}
	if auto {
		err = nil
	}
	if err != nil {
		msg(appName, i18n.Tf("失敗しました:\n%v", err), mbIconError)
		os.Exit(1)
	}
}

func installDir() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", appName)
}

// knownFolder asks Windows where a folder really is: the desktop may have
// been moved (to OneDrive, or a localized "デスクトップ" folder), and
// %USERPROFILE%\Desktop is then not what the user sees.
func knownFolder(id *windows.KNOWNFOLDERID, fallback string) string {
	if p, err := windows.KnownFolderPath(id, 0); err == nil && p != "" {
		return p
	}
	return fallback
}

func startMenuLink() string {
	return filepath.Join(knownFolder(windows.FOLDERID_Programs,
		filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`)), appName+".lnk")
}

func desktopLink() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(knownFolder(windows.FOLDERID_Desktop, filepath.Join(home, "Desktop")), appName+".lnk")
}

// oldDesktopLink is where versions before 0.3.0 put the desktop shortcut.
func oldDesktopLink() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Desktop", appName+".lnk")
}

// ---------------------------------------------------------------- install

// installOpts are the choices on the first page of the setup.
type installOpts struct {
	startMenu bool // a shortcut in the Start menu
	desktop   bool // a shortcut on the desktop
	menu      bool // "Radgin で開く" in Explorer's right-click menu
	assoc     bool // Radgin is offered for code files (Open with, Default apps)
}

// lastOpts is what the installed copy was set up with, kept by an update.
func lastOpts() installOpts {
	_, err := os.Stat(desktopLink())
	_, serr := os.Stat(startMenuLink())
	k, kerr := registry.OpenKey(registry.CURRENT_USER, menuKeys[0].key, registry.QUERY_VALUE)
	if kerr == nil {
		k.Close()
	}
	return installOpts{startMenu: serr == nil, desktop: err == nil, menu: kerr == nil,
		assoc: winassoc.Registered(winassoc.Software)}
}

// doInstall is the setup without its window (/silent: an update).
func doInstall() error {
	if !silent {
		return runGUI(false)
	}
	o := lastOpts()
	if _, err := os.Stat(filepath.Join(installDir(), exeName)); err != nil {
		o.menu, o.startMenu, o.assoc = true, true, true // a first silent install: as the window's defaults
	}
	if err := install(o, func(string, float32) {}); err != nil {
		return err
	}
	if launch {
		startApp()
	}
	selfDelete(selfPath()) // a downloaded update removes itself
	return nil
}

// install puts the app in place; step reports each part as it starts.
func install(o installOpts, step func(what string, frac float32)) error {
	dir := installDir()
	step(i18n.T("起動中の Radgin を確認しています"), 0.05)
	if err := waitClosed(filepath.Join(dir, exeName)); err != nil {
		return err
	}
	step(i18n.T("ファイルをコピーしています"), 0.15)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	exe := filepath.Join(dir, exeName)
	if err := writeAtomic(exe, payload); err != nil {
		return err
	}
	self, err := os.ReadFile(selfPath())
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, setupName), self); err != nil {
		return err
	}
	os.Remove(filepath.Join(dir, "uninstall.exe")) // the name before 0.2.1
	step(i18n.T("右クリックメニューを設定しています"), 0.45)
	removeContextMenu()
	if o.menu {
		if err := contextMenu(exe); err != nil {
			return i18n.Errorf("右クリックメニュー: %w", err)
		}
	}
	switch {
	case !o.menu:
		removeModernMenu()
	case hasModernMenu() && (!silent || modernMenuInstalled()): // an update asks no UAC
		step(i18n.T("Windows 11 の右クリックメニューに登録しています"), 0.5)
		if err := installModernMenu(dir); err != nil {
			notes = append(notes, i18n.Tf("右クリックメニューの最初の一覧には出せませんでした（「その他のオプションを確認」の中には出ます）: %v", err))
		}
	}
	step(i18n.T("ショートカットを作っています"), 0.6)
	if o.startMenu {
		if err := shortcut(startMenuLink(), exe); err != nil {
			return i18n.Errorf("スタートメニューのショートカット: %w", err)
		}
	} else {
		os.Remove(startMenuLink())
	}
	if old := oldDesktopLink(); old != desktopLink() {
		os.Remove(old) // made in the wrong place by an older version
	}
	if o.desktop {
		if err := shortcut(desktopLink(), exe); err != nil {
			return i18n.Errorf("デスクトップのショートカット: %w", err)
		}
	} else {
		os.Remove(desktopLink())
	}
	step(i18n.T("ファイルの種類を設定しています"), 0.75)
	if o.assoc {
		if err := winassoc.Register(winassoc.Software, exe); err != nil {
			return i18n.Errorf("ファイルの種類: %w", err)
		}
	} else {
		winassoc.Remove(winassoc.Software)
	}
	step(i18n.T("「インストールされているアプリ」に登録しています"), 0.85)
	if err := register(dir, len(payload)+len(self)); err != nil {
		return i18n.Errorf("「インストールされているアプリ」への登録: %w", err)
	}
	step(i18n.T("完了しました"), 1)
	return nil
}

func startApp() {
	c := exec.Command(filepath.Join(installDir(), exeName))
	c.Dir = installDir()
	c.Start()
}

// installedVersion is the version recorded when Radgin was installed (""
// when it is not installed).
func installedVersion() string {
	if _, err := os.Stat(filepath.Join(installDir(), exeName)); err != nil {
		return ""
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, uninKey, registry.QUERY_VALUE)
	if err != nil {
		return "?"
	}
	defer k.Close()
	v, _, _ := k.GetStringValue("DisplayVersion")
	if v == "" {
		return "?"
	}
	return v
}

// register lists the app in Settings → Apps → Installed apps.
func register(dir string, size int) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, uninKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	un := filepath.Join(dir, setupName)
	for name, v := range map[string]string{
		"DisplayName":          appName,
		"DisplayVersion":       version,
		"DisplayIcon":          filepath.Join(dir, exeName),
		"Publisher":            appName,
		"InstallLocation":      dir,
		"UninstallString":      `"` + un + `" /uninstall`,
		"QuietUninstallString": `"` + un + `" /uninstall /silent`,
		"InstallDate":          time.Now().Format("20060102"),
	} {
		if err := k.SetStringValue(name, v); err != nil {
			return err
		}
	}
	k.SetDWordValue("EstimatedSize", uint32(size/1024))
	k.SetDWordValue("NoModify", 1)
	k.SetDWordValue("NoRepair", 1)
	return nil
}

// ---------------------------------------------------------------- uninstall

func doUninstall() error {
	dir := installDir()
	self := selfPath()
	// a running exe cannot delete itself: work from a copy in %TEMP%
	if inside(self, dir) {
		tmp := filepath.Join(os.TempDir(), fmt.Sprintf("radgin-uninstall-%d.exe", os.Getpid()))
		b, err := os.ReadFile(self)
		if err != nil {
			return err
		}
		if err := os.WriteFile(tmp, b, 0o755); err != nil {
			return err
		}
		args := []string{"/uninstall"}
		if silent {
			args = append(args, "/silent")
		}
		return exec.Command(tmp, args...).Start()
	}
	if !silent {
		err := runGUI(true)
		selfDelete(self)
		return err
	}
	_, err := uninstall(true, func(string, float32) {})
	selfDelete(self)
	return err
}

// uninstall removes the app (and its data when wipe); failed lists what was
// in use and could not be removed.
func uninstall(wipe bool, step func(what string, frac float32)) (failed []string, err error) {
	dir := installDir()
	step(i18n.T("起動中の Radgin を確認しています"), 0.05)
	if err := waitClosed(filepath.Join(dir, exeName)); err != nil {
		return nil, err
	}
	rm := func(p string) {
		if err := os.RemoveAll(p); err != nil {
			failed = append(failed, p)
		}
	}
	step(i18n.T("右クリックメニューを外しています"), 0.15)
	removeModernMenu()
	step(i18n.T("アプリを削除しています"), 0.25)
	rm(dir)
	os.Remove(filepath.Dir(dir)) // Programs, only when empty
	step(i18n.T("ショートカットと右クリックメニューを削除しています"), 0.55)
	rm(startMenuLink())
	rm(desktopLink())
	os.Remove(oldDesktopLink())
	registry.DeleteKey(registry.CURRENT_USER, uninKey)
	removeContextMenu()
	winassoc.Remove(winassoc.Software)
	if wipe {
		step(i18n.T("設定とデータを削除しています"), 0.75)
		if !silent {
			removeCert()
		}
		for _, p := range dataPaths() {
			rm(p)
		}
	}
	step(i18n.T("完了しました"), 1)
	return failed, nil
}

// dataPaths is everything the app itself writes outside its folder.
func dataPaths() []string {
	appdata, local, tmp := os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA"), os.TempDir()
	ps := []string{
		filepath.Join(appdata, "radgin"),
		filepath.Join(appdata, "cpeditor"), // older names of the app
		filepath.Join(appdata, "radgeine"),
		filepath.Join(local, "radgin"), // build cache (core/build.go)
		filepath.Join(tmp, "radgin-run"),
		filepath.Join(tmp, "radgin-debug"),
	}
	m, _ := filepath.Glob(filepath.Join(tmp, "radgin-kernel-*.json"))
	return append(ps, m...)
}

// selfDelete removes the temporary uninstaller once it has exited.
func selfDelete(self string) {
	if b := filepath.Base(self); !strings.HasPrefix(b, "radgin-uninstall-") && !strings.HasPrefix(b, "radgin-update-") {
		return
	}
	c := exec.Command("cmd.exe")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000,
		CmdLine: `/c ping -n 3 127.0.0.1 >nul & del /f /q "` + self + `"`}
	c.Start()
}

// ---------------------------------------------------------------- helpers

func selfPath() string {
	p, err := os.Executable()
	if err != nil {
		return os.Args[0]
	}
	return p
}

func inside(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && !strings.HasPrefix(rel, "..")
}

func writeAtomic(path string, b []byte) error {
	tmp := path + ".new"
	if err := os.WriteFile(tmp, b, 0o755); err != nil {
		return err
	}
	// the antivirus may hold either file for a moment after it is written:
	// try again for a while before giving up
	var err error
	for i := 0; i < 40; i++ {
		if err = os.Rename(tmp, path); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

// inUse reports whether exe is running (or otherwise open). A running exe
// can be renamed on Windows, but not opened for writing.
func inUse(exe string) bool {
	f, err := os.OpenFile(exe, os.O_RDWR, 0)
	if err != nil {
		return !os.IsNotExist(err)
	}
	f.Close()
	return false
}

// waitClosed asks the user to close Radgin while its exe is in use (a
// running exe cannot be replaced).
func waitClosed(exe string) error {
	for {
		if _, err := os.Stat(exe); err != nil {
			return nil
		}
		if !inUse(exe) {
			return nil
		}
		if launch { // an update: wait for Radgin to be closed
			time.Sleep(time.Second)
			continue
		}
		if silent || ask(i18n.Tf("%s が起動中です。終了してから「OK」を押してください。", appName), mbOKCancel) != idOK {
			return i18n.Errorf("%s が起動中です", appName)
		}
	}
}

const (
	mbOKCancel    = 0x1
	mbYesNoCancel = 0x3
	mbYesNo       = 0x4
	mbIconError   = 0x10
	mbIconQues    = 0x20
	mbIconInfo    = 0x40
	idOK          = 1
	idYes         = 6
	idNo          = 7
)

var messageBox = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")

func msg(title, text string, flags uintptr) int {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(text)
	r, _, _ := messageBox.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), flags|0x10000 /* foreground */)
	return int(r)
}

func ask(text string, flags uintptr) int {
	return msg(i18n.Tf("%s セットアップ", appName), text, flags|mbIconQues)
}

// initLanguage picks the screen language like the app does: the "language"
// in the app's settings.json, else the Windows display language.
func initLanguage() {
	var cfg struct {
		Language string `json:"language"`
	}
	if b, err := os.ReadFile(filepath.Join(os.Getenv("APPDATA"), "radgin", "settings.json")); err == nil {
		_ = json.Unmarshal(b, &cfg)
	}
	_, _ = i18n.Set(i18n.Resolve(cfg.Language))
}
