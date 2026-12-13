package core

import (
	"fmt"
	"io"
	"net/http"
	"radgin/i18n"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// TaskRef is one row of a contest's problem list.
type TaskRef struct {
	Label     string `json:"label"` // "A", "B", …, "Ex"
	Title     string `json:"title"`
	URL       string `json:"url"`
	TimeLimit string `json:"timeLimit"` // as shown, e.g. "2 sec"
	Memory    string `json:"memory"`    // e.g. "1024 MiB"
}

var (
	contestIDRe  = regexp.MustCompile(`(?i)^[a-z][a-z0-9-]*\d$`)
	contestURLRe = regexp.MustCompile(`^https?://atcoder\.jp/contests/([^/?#]+)/?(?:tasks/?)?(?:[?#].*)?$`)
)

// ContestID returns the contest when s names a whole contest ("abc001" or
// a contest / task-list URL) rather than one problem.
func ContestID(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if m := contestURLRe.FindStringSubmatch(s); m != nil {
		return m[1], true
	}
	if contestIDRe.MatchString(s) {
		return strings.ToLower(s), true
	}
	return "", false
}

// codeLogin is returned by get when AtCoder sent us to the login page.
const codeLogin = 401

// get fetches an AtCoder page with the saved session cookie, if any.
func (a *Engine) get(u string) (string, int, error) {
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "radgin/0.1 (competitive programming editor)")
	req.Header.Set("Accept-Language", "ja")
	if s := strings.TrimSpace(a.cfg().AtCoderSession); s != "" {
		s = strings.TrimPrefix(s, "REVEL_SESSION=")
		req.AddCookie(&http.Cookie{Name: "REVEL_SESSION", Value: s})
	}
	client := &http.Client{Timeout: 15 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	code := res.StatusCode
	if strings.HasSuffix(res.Request.URL.Path, "/login") && !strings.HasSuffix(u, "/login") {
		code = codeLogin
	}
	return string(b), code, err
}

// NotStartedError says a contest has not begun yet.
type NotStartedError struct {
	Contest string
	Start   time.Time
}

func (e *NotStartedError) Error() string {
	return fmt.Sprintf(i18n.T("%s はまだ始まっていません（開始 %s）"), e.Contest, e.Start.Local().Format("1/2 15:04"))
}

var (
	startTimeRe = regexp.MustCompile(`var startTime = moment\("([^"]+)"\)`)
	endTimeRe   = regexp.MustCompile(`var endTime = moment\("([^"]+)"\)`)
	userNameRe  = regexp.MustCompile(`var userScreenName = "([^"]*)"`)
	errLogin    = error(i18n.Err(i18n.N("ログインが必要です。設定の「AtCoder セッション」にブラウザの REVEL_SESSION を入れてください")))
)

// ContestStart reads the start time from the contest's top page.
func (a *Engine) ContestStart(contest string) (time.Time, error) {
	st, _, err := a.ContestTimes(contest)
	return st, err
}

// ContestTimes reads the start and end time from the contest's top page.
// end is zero when the page does not give one.
func (a *Engine) ContestTimes(contest string) (start, end time.Time, err error) {
	page, code, err := a.get("https://atcoder.jp/contests/" + contest)
	if err != nil {
		return start, end, err
	}
	if code != 200 {
		return start, end, i18n.Errorf("コンテストが見つかりません: %s", contest)
	}
	return ParseContestTimes(page, contest)
}

// ParseContestTimes reads startTime / endTime from a contest top page.
func ParseContestTimes(page, contest string) (start, end time.Time, err error) {
	m := startTimeRe.FindStringSubmatch(page)
	if m == nil {
		return start, end, i18n.Errorf("開始時刻が読めません: %s", contest)
	}
	if start, err = time.Parse(time.RFC3339, m[1]); err != nil {
		return start, end, err
	}
	if m := endTimeRe.FindStringSubmatch(page); m != nil {
		end, _ = time.Parse(time.RFC3339, m[1])
	}
	return start, end, nil
}

// whyMissing explains a 404 for something in contest: not started yet, or
// hidden behind a login.
func (a *Engine) whyMissing(contest string) error {
	if contest == "" {
		return nil
	}
	if st, err := a.ContestStart(contest); err == nil && time.Now().Before(st) {
		return &NotStartedError{Contest: contest, Start: st}
	}
	return nil
}

// WhoAmI returns the AtCoder user the saved session belongs to ("" if none).
func (a *Engine) WhoAmI() (string, error) {
	page, code, err := a.get("https://atcoder.jp/")
	if err != nil {
		return "", err
	}
	if code != 200 {
		return "", fmt.Errorf("HTTP %d", code)
	}
	if m := userNameRe.FindStringSubmatch(page); m != nil {
		return m[1], nil
	}
	return "", nil
}

// FetchTasks lists the problems of a contest.
func (a *Engine) FetchTasks(contest string) ([]TaskRef, error) {
	u := "https://atcoder.jp/contests/" + contest + "/tasks"
	page, code, err := a.get(u)
	if err != nil {
		return nil, err
	}
	if code == codeLogin {
		return nil, errLogin
	}
	if code == 404 {
		if e := a.whyMissing(contest); e != nil {
			return nil, e
		}
		return nil, i18n.Errorf("コンテストが見つかりません（開催中ならログインが必要かもしれません）: %s", contest)
	}
	if code != 200 {
		return nil, i18n.Errorf("問題一覧の取得失敗: HTTP %d", code)
	}
	tasks := ParseTasks(page)
	if len(tasks) == 0 {
		return nil, i18n.Errorf("問題一覧が空です（開催前のコンテストかもしれません）: %s", contest)
	}
	return tasks, nil
}

// ParseTasks reads the table of a /contests/<id>/tasks page.
func ParseTasks(page string) []TaskRef {
	doc, err := html.Parse(strings.NewReader(page))
	if err != nil {
		return nil
	}
	tbody := find(doc, func(n *html.Node) bool { return n.DataAtom == atom.Tbody })
	if tbody == nil {
		return nil
	}
	var out []TaskRef
	for tr := tbody.FirstChild; tr != nil; tr = tr.NextSibling {
		if tr.DataAtom != atom.Tr {
			continue
		}
		var tds []*html.Node
		for td := tr.FirstChild; td != nil; td = td.NextSibling {
			if td.DataAtom == atom.Td {
				tds = append(tds, td)
			}
		}
		if len(tds) < 2 {
			continue
		}
		a := find(tds[0], func(n *html.Node) bool { return n.DataAtom == atom.A })
		if a == nil {
			continue
		}
		t := TaskRef{
			Label: strings.TrimSpace(textOf(tds[0])),
			Title: strings.TrimSpace(textOf(tds[1])),
			URL:   "https://atcoder.jp" + attr(a, "href"),
		}
		if len(tds) >= 4 {
			t.TimeLimit = strings.TrimSpace(textOf(tds[2]))
			t.Memory = strings.TrimSpace(textOf(tds[3]))
		}
		out = append(out, t)
	}
	return out
}
