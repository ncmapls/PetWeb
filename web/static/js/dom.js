// dom.js — помощники для создания элементов страницы.

// el создаёт элемент с классом и текстом. Текст задаётся через
// textContent, а не innerHTML, поэтому никнейм вида "<script>"
// выведется как обычный текст — это защита от XSS.
export function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

// fromHTML превращает HTML-строку от НАШЕГО сервера в готовые элементы
// (возвращает DocumentFragment). Такую строку собирает html/template,
// и весь текст пользователей в ней уже экранирован, поэтому её можно
// вставлять как HTML. Текст, который ввёл человек, сюда передавать
// нельзя — для него есть el().
export function fromHTML(html) {
  const template = document.createElement("template");
  template.innerHTML = html;
  return template.content;
}

// icon возвращает копию SVG-иконки из <template id="chat-icons">
// на странице чата (сами иконки описаны в templates/partials/icons.html).
// Содержимое <template> не входит в документ, поэтому ищем в .content.
export function icon(name) {
  const box = document.getElementById("chat-icons");
  const svg = box && box.content.querySelector(`[data-icon="${name}"] svg`);
  return svg ? svg.cloneNode(true) : el("span");
}
