// 選択範囲の行を並べ替える。editor.write の権限が要る。
function sortSelection(desc) {
  const sel = radgix.editor.getSelection();
  if (sel === "") {
    radgix.ui.notify("行を選んでから使ってください");
    return;
  }
  const lines = sel.split("\n");
  lines.sort();
  if (desc) lines.reverse();
  radgix.editor.replaceSelection(lines.join("\n"));
  radgix.ui.notify(lines.length + " 行を並べ替えました");
}

radgix.command("asc", "選択行を昇順に並べ替える", function () { sortSelection(false); });
radgix.command("desc", "選択行を降順に並べ替える", function () { sortSelection(true); });
