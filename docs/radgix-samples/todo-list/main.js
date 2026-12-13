// 宣言型のパネル: render は「見た目のデータ」を返すだけ。
// ボタンや入力で onEvent が呼ばれ、そのあと render がもう一度呼ばれる。
const todos = [];

radgix.ui.panel({
  title: "Todo",
  render: function () {
    return {
      type: "column",
      children: [
        { type: "input", id: "add", placeholder: "やること（Enter で追加）" },
        todos.length
          ? { type: "list", id: "todo", items: todos.map((t) => "☐ " + t) }
          : { type: "text", dim: true, text: "まだありません" },
        { type: "separator" },
        { type: "text", dim: true, text: "行をクリックすると、消えます" },
      ],
    };
  },
  onEvent: function (id, value) {
    if (id === "add" && value.trim() !== "") todos.push(value.trim());
    if (id === "todo") todos.splice(Number(value), 1);
    radgix.ui.status(todos.length ? "Todo " + todos.length : "");
  },
});
