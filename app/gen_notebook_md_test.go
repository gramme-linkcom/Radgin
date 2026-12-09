package main

import (
	"image"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/text"

	"radgin/theme"
)

const mdSample = "# 第4回のノートブック：手法を変えてベースラインと比べる\n\n" +
	"第3回のベースライン（フィルタ＋異常度の計算）を基準に、**前処理・特徴量・異常度の計算・後処理** を変えて、班の目標に近づくかを比べる。\n\n" +
	"今回から、追加でいただいた **良品の画像25枚（良品26〜50）** と、`defects.csv` を使う。\n" +
	"良品が増えたことで、過検出を評価できるようになった。\n\n" +
	"## 進め方\n\nコードを記述する必要はない。\n\n" +
	"| 演習 | ステップ | 内容 |\n|---|---|---|\n" +
	"| 演習1　準備 | 1〜3 | データの読み込み、関数の定義（最初に1回だけ実行する） |\n" +
	"| 演習2　手法を試す | 4〜8 | 1回目はベースラインを実行する。2回目以降は、ステップ4の設定を1つ変えて実行し、記録する |\n" +
	"| 演習3　結果を確かめる | 9〜10 | 傷の位置が合っているかを確かめ、発表用の図を保存する |\n\n" +
	"不明な行は **ColabのAI支援機能（Gemini）に質問** してよい。\n\n" +
	"> **データの取り扱い**：画像と資料はお借りしたものである。\n> 生成AI（ChatGPTなど）に **画像をアップロードしないこと**（コードに関する質問は可）。\n"

func TestMarkdownTable(t *testing.T) {
	tb := parseMDTable([]string{"| a | b |", "|:-|-:|", `| 1 | 2 \| 3 |`})
	if len(tb.head) != 2 || len(tb.rows) != 1 || tb.rows[0][1] != "2 | 3" || tb.align[1] != text.End {
		t.Fatalf("%+v", tb)
	}
	u := &UI{f: loadFonts("", "")}
	sp := u.mdSpans("x **b** `c` [l](u)", 14, false)
	if len(sp) != 6 || sp[1].Content != "b" || sp[3].Content != "c" || sp[5].Content != "l" {
		t.Fatalf("%+v", sp)
	}
}

func TestShotMarkdown(t *testing.T) {
	u := &UI{f: loadFonts("", "")}
	shot(t, "markdown", image.Pt(1100, 560), func(gtx layout.Context) {
		theme.Fill(gtx, image.Rectangle{Max: gtx.Constraints.Max}, theme.Bg1)
		defer op.Offset(image.Pt(16, 12)).Push(gtx.Ops).Pop()
		gtx.Constraints.Max.X -= 32
		gtx.Constraints.Min = image.Point{}
		u.renderMarkdown(gtx, mdSample)
	})
}
