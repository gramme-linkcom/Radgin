// Package radgix runs user extensions (Radgix, the experimental mode of
// Radgin). An extension is a folder with extension.json and a JavaScript
// file, run by goja inside Radgin. Nothing here touches the editor's own
// state: the app gives the host an Env and draws what the extensions ask for.
// With Radgix off, nothing in this package is started.
package radgix

import (
	"encoding/json"
	"errors"
	"path"
	"radgin/i18n"
	"regexp"
	"sort"
	"strings"
)

// APIVersion is the version of the radgix.* API this build offers. An
// extension that asks for a newer one is refused.
const APIVersion = 2

// Permissions are what an extension may ask for (extension.json
// "permissions"), with the line shown in the install prompt. An API call that
// needs one the extension was not given fails.
var Permissions = map[string]string{
	"ui":           i18n.N("サイドバーのパネル、ステータスバーの項目、通知を出す"),
	"editor.read":  i18n.N("開いているファイルの内容と選択範囲を読む"),
	"editor.write": i18n.N("開いているファイルの内容を書き換える"),
	"fs.read":      i18n.N("開いているフォルダーの中のファイルを読む"),
	"net":          i18n.N("インターネットに接続する（hosts に書かれた相手だけ）"),
	"auth":         i18n.N("ブラウザーでサインインして、その鍵を受け取る"),
	"secrets":      i18n.N("鍵などを暗号化して、この PC に保存する"),
	"kernel":       i18n.N("ノートブックのカーネルを足す（セルの中身は、拡張機能が決めたサーバーに送られます）"),
}

// PermissionNames lists them in a fixed order.
func PermissionNames() []string {
	var n []string
	for k := range Permissions {
		n = append(n, k)
	}
	sort.Strings(n)
	return n
}

// Manifest is extension.json.
type Manifest struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Publisher   string   `json:"publisher,omitempty"`
	Description string   `json:"description,omitempty"`
	API         int      `json:"api"`
	Main        string   `json:"main,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
	Hosts       []string `json:"hosts,omitempty"` // where net and auth may go ("api.example.com", "*.example.com")
}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)

// ParseManifest reads and checks extension.json.
func ParseManifest(b []byte) (Manifest, error) {
	var m Manifest
	dec := json.NewDecoder(strings.NewReader(string(b)))
	if err := dec.Decode(&m); err != nil {
		return m, i18n.Errorf("extension.json を読めません: %v", err)
	}
	if !idRe.MatchString(m.ID) {
		return m, errors.New(i18n.T("id は、英小文字・数字・. _ - の 2〜64 文字にしてください"))
	}
	if strings.TrimSpace(m.Name) == "" || len(m.Name) > 80 {
		return m, errors.New(i18n.T("name がありません（80 文字まで）"))
	}
	if strings.TrimSpace(m.Version) == "" || len(m.Version) > 32 {
		return m, errors.New(i18n.T("version がありません"))
	}
	if len(m.Description) > 400 || len(m.Publisher) > 80 {
		return m, errors.New(i18n.T("description か publisher が長すぎます"))
	}
	if m.API < 1 {
		return m, errors.New(i18n.T("api（対応する API の版）がありません"))
	}
	if m.API > APIVersion {
		return m, i18n.Errorf("この Radgin は API %d までです（拡張は %d を要求）。Radgin を更新してください", APIVersion, m.API)
	}
	if m.Main == "" {
		m.Main = "main.js"
	}
	if !safeRel(m.Main) || !strings.HasSuffix(m.Main, ".js") {
		return m, errors.New(i18n.T("main は、フォルダー内の .js ファイルにしてください"))
	}
	seen := map[string]bool{}
	for _, p := range m.Permissions {
		if _, ok := Permissions[p]; !ok {
			return m, i18n.Errorf("権限「%s」には、この版の Radgix は対応していません", p)
		}
		if seen[p] {
			return m, i18n.Errorf("権限「%s」が重複しています", p)
		}
		seen[p] = true
	}
	if err := validHosts(m); err != nil {
		return m, err
	}
	return m, nil
}

// safeRel: a relative path inside the folder (slashes, no "..", not absolute).
func safeRel(p string) bool {
	if p == "" || strings.ContainsAny(p, "\\:\x00") || strings.HasPrefix(p, "/") {
		return false
	}
	c := path.Clean(p)
	return c == p && c != "." && c != ".." && !strings.HasPrefix(c, "../")
}

// Has reports whether the manifest asks for the permission.
func (m Manifest) Has(perm string) bool {
	for _, p := range m.Permissions {
		if p == perm {
			return true
		}
	}
	return false
}
