package core

import (
	"fmt"
	"html"
	"radgin/i18n"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type FetchResult struct {
	URL         string     `json:"url"`
	Title       string     `json:"title"`
	TimeLimitMs int        `json:"timeLimitMs"`
	MemoryMB    int        `json:"memoryMB"`
	Statement   []Block    `json:"statement"`
	Tests       []TestCase `json:"tests"`
}

var (
	shortIDRe  = regexp.MustCompile(`(?i)^([a-z]+\d+)[\s_-]*([a-z]|ex|\d)$`)
	sampleRe   = regexp.MustCompile(`(?s)<h3>\s*(入力例|出力例|Sample Input|Sample Output)\s*(\d+)\s*</h3>\s*<pre[^>]*>(.*?)</pre>`)
	titleRe    = regexp.MustCompile(`(?s)<title>(.*?)</title>`)
	tlRe       = regexp.MustCompile(`(?:実行時間制限|Time Limit):\s*([\d.]+)\s*sec`)
	mlRe       = regexp.MustCompile(`(?:メモリ制限|Memory Limit):\s*(\d+)\s*Mi?B`)
	tagRe      = regexp.MustCompile(`<[^>]+>`)
	langJaRe   = regexp.MustCompile(`(?s)<span class="lang-ja">(.*?)<span class="lang-en">`)
	contestURL = "https://atcoder.jp/contests/%s/tasks/%s_%s"
)

// normalizeTaskURL accepts a full URL or shorthands like "abc300a", "abc300_a", "abc300 a".
func normalizeTaskURL(s string) (string, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return s, nil
	}
	m := shortIDRe.FindStringSubmatch(s)
	if m == nil {
		return "", i18n.Errorf("URL か abc300a のような問題IDを入力してください")
	}
	c := strings.ToLower(m[1])
	return fmt.Sprintf(contestURL, c, c, strings.ToLower(m[2])), nil
}

// taskContest returns the contest id in a task URL.
func taskContest(u string) string {
	const pre = "/contests/"
	i := strings.Index(u, pre)
	if i < 0 {
		return ""
	}
	rest := u[i+len(pre):]
	if j := strings.Index(rest, "/"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

func (a *Engine) FetchSamples(target string) (FetchResult, error) {
	u, err := normalizeTaskURL(target)
	if err != nil {
		return FetchResult{}, err
	}
	page, code, err := a.get(u)
	if err != nil {
		return FetchResult{}, err
	}
	if code == codeLogin {
		return FetchResult{}, errLogin
	}
	if code == 404 {
		if e := a.whyMissing(taskContest(u)); e != nil {
			return FetchResult{}, e
		}
		// Old contests number their tasks (abc001_1), so "abc001a" misses:
		// look the letter up in the contest's task list instead.
		if m := shortIDRe.FindStringSubmatch(strings.TrimSpace(target)); m != nil {
			if tasks, err := a.FetchTasks(strings.ToLower(m[1])); err == nil {
				for _, t := range tasks {
					if strings.EqualFold(t.Label, m[2]) && t.URL != u {
						return a.FetchSamples(t.URL)
					}
				}
			}
		}
		msg := i18n.Tf("問題が見つかりません (404): %s", u)
		if strings.TrimSpace(a.cfg().AtCoderSession) == "" {
			msg += i18n.T(" — 開催中のコンテストは、設定の「AtCoder セッション」を入れると取得できる場合があります")
		}
		return FetchResult{}, fmt.Errorf("%s", msg)
	}
	if code != 200 {
		return FetchResult{}, i18n.Errorf("取得失敗: HTTP %d", code)
	}
	out := FetchResult{URL: u, Tests: []TestCase{}}
	if m := titleRe.FindStringSubmatch(page); m != nil {
		out.Title = strings.TrimSpace(html.UnescapeString(m[1]))
	}
	if m := tlRe.FindStringSubmatch(page); m != nil {
		if f, err := strconv.ParseFloat(m[1], 64); err == nil {
			out.TimeLimitMs = int(f * 1000)
		}
	}
	if m := mlRe.FindStringSubmatch(page); m != nil {
		out.MemoryMB, _ = strconv.Atoi(m[1])
	}
	out.Statement = ParseStatement(page)
	body := page
	if m := langJaRe.FindStringSubmatch(page); m != nil {
		body = m[1] // avoid duplicates from the English half
	}
	ins, outs := map[int]string{}, map[int]string{}
	for _, m := range sampleRe.FindAllStringSubmatch(body, -1) {
		n, _ := strconv.Atoi(m[2])
		text := html.UnescapeString(tagRe.ReplaceAllString(m[3], ""))
		text = strings.ReplaceAll(text, "\r\n", "\n")
		text = strings.TrimLeft(text, "\n")
		if strings.Contains(m[1], "入力") || strings.Contains(m[1], "Input") {
			ins[n] = text
		} else {
			outs[n] = text
		}
	}
	var keys []int
	for k := range ins {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, k := range keys {
		out.Tests = append(out.Tests, TestCase{Input: ins[k], Expected: outs[k]})
	}
	if len(out.Tests) == 0 {
		return out, i18n.Errorf("サンプルが見つかりませんでした: %s", u)
	}
	return out, nil
}
