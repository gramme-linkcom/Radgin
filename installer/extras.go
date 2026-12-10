//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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
		k.SetStringValue("", "Radgin で開く")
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

func doUpdate() error {
	cl := &http.Client{Timeout: 20 * time.Second}
	req, _ := http.NewRequest("GET", releaseAPI, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Radgin-updater")
	resp, err := cl.Do(req)
	if err != nil {
		return fmt.Errorf("更新を確認できません（ネットにつながっていますか？）: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		if !silent && !auto {
			msg(appName, "公開されているリリースがまだありません。", mbIconInfo)
		}
		return nil
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("GitHub から %s が返りました", resp.Status)
	}
	var r release
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return err
	}
	url, size := "", int64(0)
	for _, a := range r.Assets {
		if strings.EqualFold(a.Name, setupName) {
			url, size = a.URL, a.Size
		}
	}
	if !newer(r.Tag, version) || url == "" {
		if !silent && !auto {
			msg(appName, "最新です（"+version+"）。", mbIconInfo)
		}
		return nil
	}
	if !silent && ask(fmt.Sprintf("新しい版 %s があります（今は %s）。\n\n更新しますか？（%.1f MB をダウンロードします。Radgin は更新のあと自動で起動し直します）", r.Tag, version, float64(size)/1e6), mbYesNo) != idYes {
		return nil
	}
	dl := &http.Client{Timeout: 10 * time.Minute}
	res, err := dl.Get(url)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("ダウンロードに失敗しました: %s", res.Status)
	}
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("radgin-update-%d.exe", os.Getpid()))
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, res.Body)
	f.Close()
	if err == nil && size > 0 && n != size {
		err = fmt.Errorf("ダウンロードが途中で切れました")
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	// the new setup replaces the app (waiting until Radgin is closed)
	selfDelete(selfPath())
	if !silent {
		msg(appName, "ダウンロードしました。Radgin を終了すると更新が始まります。", mbIconInfo)
	}
	return exec.Command(tmp, "/silent", "/launch").Start()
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
