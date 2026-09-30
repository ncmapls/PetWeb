// dom.js — помощник для создания элементов страницы.

// el создаёт элемент с классом и текстом. Текст задаётся через
// textContent, а не innerHTML, поэтому никнейм вида "<script>"
// выведется как обычный текст — это защита от XSS.
export function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}
