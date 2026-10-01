// lightbox.js — просмотр фотографий на весь экран.
//
// Клик по фото из галереи, по аватару в профиле или по фото в чате
// открывает его поверх страницы. Стрелки ← → листают, Esc или клик
// по фону закрывают.
import { el } from "./dom.js";

// Какие картинки открываются в просмотрщике.
const SELECTOR = ".gallery img, .profile-avatar img, .msg-photo img";

// iconButton создаёт круглую кнопку просмотрщика с SVG-иконкой.
// path — контур иконки в формате SVG (атрибут d).
function iconButton(className, label, path, onClick) {
  const button = el("button", className);
  button.type = "button";
  button.setAttribute("aria-label", label);
  button.innerHTML = '<svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><path d="' + path + '"/></svg>';
  button.addEventListener("click", (e) => {
    e.stopPropagation(); // иначе клик «провалится» на фон и закроет просмотр
    onClick();
  });
  return button;
}

export function initLightbox() {
  let overlay = null;
  let view = null;
  let images = [];
  let index = 0;

  const show = (i) => {
    index = (i + images.length) % images.length; // листание по кругу
    view.src = images[index].src;
  };
  const close = () => {
    overlay.remove();
    overlay = null;
    document.removeEventListener("keydown", onKey);
  };
  const onKey = (e) => {
    if (e.key === "Escape") close();
    else if (e.key === "ArrowRight") show(index + 1);
    else if (e.key === "ArrowLeft") show(index - 1);
  };

  const open = (list, i) => {
    images = list;
    overlay = el("div", "lightbox");
    view = el("img");
    view.alt = "";
    overlay.append(view, iconButton("lb-close", "Закрыть", "M6 6l12 12M18 6L6 18", close));
    if (images.length > 1) {
      overlay.append(
        iconButton("lb-prev", "Предыдущее фото", "M15 18l-6-6 6-6", () => show(index - 1)),
        iconButton("lb-next", "Следующее фото", "M9 6l6 6-6 6", () => show(index + 1)),
      );
    }
    overlay.addEventListener("click", (e) => { if (e.target === overlay) close(); });
    document.body.append(overlay);
    document.addEventListener("keydown", onKey);
    show(i);
  };

  // Клики слушаем на всём документе (делегирование): так открываются
  // и фото, пришедшие в чат уже после загрузки страницы. Список для
  // листания собирается в момент клика — из всех фото на странице.
  document.addEventListener("click", (e) => {
    const img = e.target.closest(SELECTOR);
    // С Ctrl или Shift — пусть браузер откроет фото в новой вкладке.
    if (!img || e.ctrlKey || e.metaKey || e.shiftKey) return;
    e.preventDefault(); // фото в чате обёрнуто в ссылку — не переходим по ней
    const all = [...document.querySelectorAll(SELECTOR)];
    open(all, all.indexOf(img));
  });
}
