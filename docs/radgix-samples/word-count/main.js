// 選択範囲（なければ全体）を数えて、ステータスバーに出す。
function count() {
  const sel = radgix.editor.getSelection();
  const text = sel !== "" ? sel : radgix.editor.getText();
  const lines = text === "" ? 0 : text.split("\n").length;
  const words = (text.match(/\S+/g) || []).length;
  radgix.ui.status(lines + " 行 / " + words + " 語 / " + Array.from(text).length + " 文字");
}

radgix.command("count", "数える", count);
radgix.on("open", count);
radgix.on("save", count);
