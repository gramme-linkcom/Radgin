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
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows/registry"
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
		msg(appName, "失敗しました:\n"+err.Error(), mbIconError)
		os.Exit(1)
	}
}

func installDir() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", appName)
}

func startMenuLink() string {
	return filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs`, appName+".lnk")
}

func desktopLink() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Desktop", appName+".lnk")
}

// ---------------------------------------------------------------- install

func doInstall() error {
	dir := installDir()
	if !silent && ask(appName+" "+version+" をインストールします。\n\n場所: "+dir+"\n（管理者の権限は要りません）", mbOKCancel) != idOK {
		return nil
	}
	if err := waitClosed(filepath.Join(dir, exeName)); err != nil {
		return err
	}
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
	if err := contextMenu(exe); err != nil {
		return fmt.Errorf("右クリックメニュー: %w", err)
	}
	if err := shortcut(startMenuLink(), exe); err != nil {
		return fmt.Errorf("スタートメニューのショートカット: %w", err)
	}
	if !silent && ask("デスクトップにショートカットを作りますか？", mbYesNo) == idYes {
		shortcut(desktopLink(), exe)
	}
	if err := register(dir, len(payload)+len(self)); err != nil {
		return fmt.Errorf("「インストールされているアプリ」への登録: %w", err)
	}
	if launch || !silent && ask("インストールしました。\n今すぐ "+appName+" を起動しますか？", mbYesNo) == idYes {
		c := exec.Command(exe)
		c.Dir = dir
		c.Start()
	}
	selfDelete(selfPath()) // a downloaded update removes itself
	return nil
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
	keepData := false
	if !silent {
		switch ask(appName+" をアンインストールします。\n\n設定・保存した問題・履歴などのデータも消しますか？\n\n「はい」: すべて消す（完全アンインストール）\n「いいえ」: データは残す", mbYesNoCancel) {
		case idYes:
		case idNo:
			keepData = true
		default:
			selfDelete(self)
			return nil
		}
	}
	if err := waitClosed(filepath.Join(dir, exeName)); err != nil {
		selfDelete(self)
		return err
	}
	var failed []string
	rm := func(p string) {
		if err := os.RemoveAll(p); err != nil {
			failed = append(failed, p)
		}
	}
	rm(dir)
	os.Remove(filepath.Dir(dir)) // Programs, only when empty
	rm(startMenuLink())
	rm(desktopLink())
	registry.DeleteKey(registry.CURRENT_USER, uninKey)
	removeContextMenu()
	if !keepData {
		for _, p := range dataPaths() {
			rm(p)
		}
	}
	if !silent {
		text := "アンインストールしました。"
		if len(failed) > 0 {
			text += "\n\n次のものは使用中で消せませんでした（再起動後に手で消してください）:\n" + strings.Join(failed, "\n")
		}
		msg(appName, text, mbIconInfo)
	}
	selfDelete(self)
	return nil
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
	return os.Rename(tmp, path)
}

// waitClosed asks the user to close Radgin while its exe is in use (a
// running exe cannot be renamed).
func waitClosed(exe string) error {
	for {
		if _, err := os.Stat(exe); err != nil {
			return nil
		}
		if os.Rename(exe, exe+".chk") == nil {
			os.Rename(exe+".chk", exe)
			return nil
		}
		if launch { // an update: wait for Radgin to be closed
			time.Sleep(time.Second)
			continue
		}
		if silent || ask(appName+" が起動中です。終了してから「OK」を押してください。", mbOKCancel) != idOK {
			return fmt.Errorf("%s が起動中です", appName)
		}
	}
}

// shortcut makes a .lnk with the Windows Script Host (no extra libraries).
func shortcut(lnk, target string) error {
	os.MkdirAll(filepath.Dir(lnk), 0o755)
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	script := "$s=(New-Object -ComObject WScript.Shell).CreateShortcut(" + q(lnk) + ");" +
		"$s.TargetPath=" + q(target) + ";$s.WorkingDirectory=" + q(filepath.Dir(target)) + ";" +
		"$s.IconLocation=" + q(target+",0") + ";$s.Save()"
	c := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("%v %s", err, out)
	}
	return nil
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

func ask(text string, flags uintptr) int { return msg(appName+" セットアップ", text, flags|mbIconQues) }
