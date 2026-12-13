//go:build windows

package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"radgin/i18n"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"
)

// ---------------------------------------------------------------- "Radgin で開く" in Explorer's right-click menu
//
// For files, folders and a folder's background, for the current user only
// (HKCU\Software\Classes). On Windows 11 it is under "その他のオプションを表示".

var menuKeys = []struct{ key, arg string }{
	{`Software\Classes\*\shell\Radgin`, "%1"},
	{`Software\Classes\Directory\shell\Radgin`, "%1"},
	{`Software\Classes\Directory\Background\shell\Radgin`, "%V"},
}

func contextMenu(exe string) error {
	for _, m := range menuKeys {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, m.key, registry.SET_VALUE)
		if err != nil {
			return err
		}
		k.SetStringValue("", i18n.T("Radgin で開く"))
		k.SetStringValue("Icon", `"`+exe+`",0`)
		k.Close()
		c, _, err := registry.CreateKey(registry.CURRENT_USER, m.key+`\command`, registry.SET_VALUE)
		if err != nil {
			return err
		}
		err = c.SetStringValue("", `"`+exe+`" "`+m.arg+`"`)
		c.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func removeContextMenu() {
	for _, m := range menuKeys {
		registry.DeleteKey(registry.CURRENT_USER, m.key+`\command`)
		registry.DeleteKey(registry.CURRENT_USER, m.key)
	}
}

// ---------------------------------------------------------------- update from GitHub Releases
//
// /update looks at the latest release of the repository; when its tag is a
// newer version and it has a RadginSetup.exe, that is downloaded and run
// (/silent /launch: it waits for Radgin to close, replaces it, starts it).

const releaseAPI = "https://api.github.com/repos/gramme-linkcom/Radgin/releases/latest"

type release struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

// relInfo is the latest release's installer.
type relInfo struct {
	tag, url string
	size     int64
}

// latestRelease asks GitHub for the latest release; nil when none is
// published yet.
func latestRelease() (*relInfo, error) {
	cl := &http.Client{Timeout: 20 * time.Second}
	req, _ := http.NewRequest("GET", releaseAPI, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Radgin-updater")
	resp, err := cl.Do(req)
	if err != nil {
		return nil, i18n.Errorf("更新を確認できません（ネットにつながっていますか？）: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return nil, nil
	}
	if resp.StatusCode != 200 {
		return nil, i18n.Errorf("GitHub から %s が返りました", resp.Status)
	}
	var r release
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, err
	}
	info := &relInfo{tag: r.Tag}
	for _, a := range r.Assets {
		if strings.EqualFold(a.Name, setupName) {
			info.url, info.size = a.URL, a.Size
		}
	}
	return info, nil
}

// download saves the installer to a temporary file; progress (may be nil)
// is told the bytes received so far.
func download(url string, size int64, progress func(int64)) (string, error) {
	dl := &http.Client{Timeout: 10 * time.Minute}
	res, err := dl.Get(url)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", i18n.Errorf("ダウンロードに失敗しました: %s", res.Status)
	}
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("radgin-update-%d.exe", os.Getpid()))
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	var n int64
	buf := make([]byte, 64<<10)
	for {
		k, rerr := res.Body.Read(buf)
		if k > 0 {
			if _, werr := f.Write(buf[:k]); werr != nil {
				err = werr
				break
			}
			n += int64(k)
			if progress != nil {
				progress(n)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			err = rerr
			break
		}
	}
	f.Close()
	if err == nil && size > 0 && n != size {
		err = i18n.Errorf("ダウンロードが途中で切れました")
	}
	if err != nil {
		os.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// startUpdate runs the downloaded setup: it waits for Radgin to close,
// replaces it and starts it again. This copy is deleted afterwards.
func startUpdate(tmp string) error {
	selfDelete(selfPath())
	return exec.Command(tmp, "/silent", "/launch").Start()
}

func doUpdate() error {
	info, err := latestRelease()
	has := err == nil && info != nil && info.url != "" && newer(info.tag, version)
	if silent {
		if !has {
			return err
		}
		tmp, err := download(info.url, info.size, nil)
		if err != nil {
			return err
		}
		return startUpdate(tmp)
	}
	if auto && !has {
		return nil // from the app at startup: nothing to say
	}
	u := &updState{}
	switch {
	case err != nil:
		u.err = err
	case info == nil:
		u.note = i18n.T("公開されているリリースがまだありません。")
	case !has:
		u.note = i18n.Tf("お使いの %s は最新の版です（%s）。", appName, version)
	default:
		u.tag, u.url, u.size = info.tag, info.url, info.size
	}
	return runUpdateGUI(u)
}

// newer reports whether tag (v1.2.3) is a later version than cur.
func newer(tag, cur string) bool {
	parse := func(s string) []int {
		s = strings.TrimPrefix(strings.TrimSpace(s), "v")
		var v []int
		for _, p := range strings.Split(s, ".") {
			n, _ := strconv.Atoi(strings.TrimFunc(p, func(r rune) bool { return r < '0' || r > '9' }))
			v = append(v, n)
		}
		return v
	}
	a, b := parse(tag), parse(cur)
	for i := 0; i < max(len(a), len(b)); i++ {
		x, y := 0, 0
		if i < len(a) {
			x = a[i]
		}
		if i < len(b) {
			y = b[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// ---------------------------------------------------------------- "Radgin で開く" in Windows 11's first menu
//
// Windows 11 shows only packaged handlers in its short right-click menu. The
// build (shellext/build.ps1) makes RadginMenu.dll and a signed sparse package
// that registers it; the package is signed with Radgin's own (self-signed)
// certificate, which has to be trusted once — with the administrator's OK
// (UAC). A build without the signing key has none of it, and only the
// classic menu above is used.

//go:embed all:payload/menu
var menuFS embed.FS

const (
	menuPkgName = "Radgin.ContextMenu"
	menuDLL     = "RadginMenu.dll"
)

// notes are things worth telling the user at the end (not errors).
var notes []string

func menuFile(name string) []byte {
	b, _ := menuFS.ReadFile("payload/menu/" + name)
	return b
}

// hasModernMenu reports whether this build carries the signed package.
func hasModernMenu() bool {
	return len(menuFile("RadginMenu.msix")) > 0 && len(menuFile("Radgin.cer")) > 0
}

func psRun(script string) (string, error) {
	c := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := c.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func psq(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// installModernMenu puts the DLL beside radgin.exe and registers the package.
func installModernMenu(dir string) error {
	// a DLL in use by Explorer cannot be overwritten, but it can be renamed
	dll := filepath.Join(dir, menuDLL)
	if _, err := os.Stat(dll); err == nil {
		old := fmt.Sprintf("%s.old%d", dll, time.Now().UnixNano())
		if err := os.Rename(dll, old); err != nil {
			return err
		}
	}
	if err := os.WriteFile(dll, menuFile(menuDLL), 0o644); err != nil {
		return err
	}
	if m, _ := filepath.Glob(dll + ".old*"); len(m) > 0 {
		for _, p := range m {
			os.Remove(p) // the ones no longer loaded
		}
	}
	tmp, err := os.MkdirTemp("", "radgin-menu")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	cer := filepath.Join(tmp, "Radgin.cer")
	msix := filepath.Join(tmp, "RadginMenu.msix")
	os.WriteFile(cer, menuFile("Radgin.cer"), 0o644)
	os.WriteFile(msix, menuFile("RadginMenu.msix"), 0o644)

	// trust the certificate once (LocalMachine\TrustedPeople needs UAC)
	out, _ := psRun(`$c=New-Object Security.Cryptography.X509Certificates.X509Certificate2(` + psq(cer) + `);` +
		`if(Test-Path ('Cert:\LocalMachine\TrustedPeople\'+$c.Thumbprint)){'yes'}else{'no'}`)
	if out != "yes" {
		if _, err := psRun(`$p=Start-Process certutil -ArgumentList '-addstore','TrustedPeople',` + psq(`"`+cer+`"`) +
			` -Verb RunAs -Wait -WindowStyle Hidden -PassThru; exit $p.ExitCode`); err != nil {
			return i18n.Errorf("証明書を信頼できませんでした（管理者の確認が取り消されたかもしれません）")
		}
	}
	if out, err := psRun(`Add-AppxPackage -Path ` + psq(msix) + ` -ExternalLocation ` + psq(dir) +
		` -ForceUpdateFromAnyVersion`); err != nil {
		return i18n.Errorf("パッケージを登録できませんでした: %s", out)
	}
	return nil
}

// removeModernMenu unregisters the package (the DLL goes with the folder).
func removeModernMenu() {
	psRun(`Get-AppxPackage ` + menuPkgName + ` | Remove-AppxPackage`)
}

// modernMenuInstalled reports whether the package is registered for this user.
func modernMenuInstalled() bool {
	out, _ := psRun(`if(Get-AppxPackage ` + menuPkgName + `){'yes'}`)
	return out == "yes"
}

// removeCert stops trusting Radgin's certificate (a full uninstall; UAC).
func removeCert() {
	cer := menuFile("Radgin.cer")
	if len(cer) == 0 {
		return
	}
	tmp, err := os.MkdirTemp("", "radgin-menu")
	if err != nil {
		return
	}
	defer os.RemoveAll(tmp)
	p := filepath.Join(tmp, "Radgin.cer")
	os.WriteFile(p, cer, 0o644)
	psRun(`$c=New-Object Security.Cryptography.X509Certificates.X509Certificate2(` + psq(p) + `);` +
		`if(Test-Path ('Cert:\LocalMachine\TrustedPeople\'+$c.Thumbprint)){` +
		`Start-Process certutil -ArgumentList '-delstore','TrustedPeople',$c.Thumbprint -Verb RunAs -Wait -WindowStyle Hidden}`)
}
