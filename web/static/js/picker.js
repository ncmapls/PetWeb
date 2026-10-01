// picker.js — панель «Эмодзи / Стикеры / GIF» у поля ввода, как в Telegram.
//
// Кнопка со смайликом открывает панель над полем ввода. Вкладки:
//   • Эмодзи — клик вставляет эмодзи в текст туда, где стоит курсор;
//     недавние запоминаются в браузере (localStorage);
//   • Стикеры — встроенный набор «Котик Пет» и свои стикеры из картинок;
//     клик сразу отправляет стикер;
//   • GIF — поиск по GIPHY (через наш сервер, если задан ключ) и недавние
//     гифки; клик сразу отправляет гифку.
// Данные для стикеров и GIF (/api/picker) загружаются при первом открытии
// этих вкладок и загружаются заново, когда что-то в них меняется.
import { el, icon } from "./dom.js";
import { EMOJI } from "./emoji-data.js";
import { showError } from "./composer.js";
import { local } from "./storage.js";

const RECENT_KEY = "recent-emoji"; // ключ в localStorage для недавних эмодзи
const RECENT_MAX = 32;
const SEARCH_DELAY = 400; // через сколько мс после последней буквы искать GIF

// getJSON / postJSON — запросы к нашему серверу за JSON.
async function getJSON(url) {
  const res = await fetch(url, { headers: { Accept: "application/json" } });
  const data = await res.json().catch(() => null);
  if (!res.ok || !data) throw new Error(data?.error || "Сервер не ответил, попробуйте ещё раз");
  return data;
}

async function post(url, body) {
  const res = await fetch(url, { method: "POST", body, headers: { Accept: "application/json" } });
  if (!res.ok) {
    const data = await res.json().catch(() => null);
    throw new Error(data?.error || "Не получилось, попробуйте ещё раз");
  }
  return res.status === 204 ? null : res.json();
}

// title — заголовок раздела панели («Недавние», «Котик Пет»).
const title = (text) => el("p", "picker-title", text);

export function initPicker(chat, send) {
  const form = chat.root.querySelector("#composer");
  const toggle = form.querySelector(".composer-emoji");
  const panel = form.querySelector(".picker");
  const input = form.querySelector("textarea");
  if (!toggle || !panel) return;
  toggle.hidden = false;

  const panes = {};
  panel.querySelectorAll("[data-pane]").forEach((pane) => { panes[pane.dataset.pane] = pane; });
  const tabs = [...panel.querySelectorAll("[data-tab]")];
  let current = "emoji";
  let data = null; // ответ /api/picker; null — нужно загрузить заново

  // ---------- Открыть, закрыть, переключить вкладку ----------

  const open = () => {
    panel.hidden = false;
    toggle.setAttribute("aria-expanded", "true");
    showTab(current);
  };
  const close = () => {
    panel.hidden = true;
    toggle.setAttribute("aria-expanded", "false");
  };
  toggle.addEventListener("click", () => (panel.hidden ? open() : close()));
  tabs.forEach((tab) => tab.addEventListener("click", () => showTab(tab.dataset.tab)));
  // Клик мимо поля ввода и панели или Esc — закрыть. Клик по полю ввода
  // панель не закрывает: можно вставить эмодзи и продолжить печатать.
  document.addEventListener("click", (e) => {
    if (!panel.hidden && !form.contains(e.target)) close();
  });
  document.addEventListener("keydown", (e) => {
    if (e.key === "Escape" && !panel.hidden) close();
  });

  function showTab(name) {
    current = name;
    tabs.forEach((tab) => tab.classList.toggle("active", tab.dataset.tab === name));
    for (const [key, pane] of Object.entries(panes)) pane.hidden = key !== name;
    if (name === "emoji") renderEmoji();
    else load().then(() => (name === "stickers" ? renderStickers() : renderGifs())).catch(() => {}); // ошибку уже показал load
  }

  // load загружает данные для стикеров и GIF, если их ещё нет.
  async function load() {
    if (data) return;
    try {
      data = await getJSON("/api/picker");
    } catch (err) {
      showError(chat, err.message);
      throw err;
    }
  }

  // reload — данные изменились (добавили стикер, отправили гифку):
  // загрузить заново и перерисовать открытую вкладку.
  function reload() {
    data = null;
    if (!panel.hidden && current !== "emoji") showTab(current);
  }

  // ---------- Эмодзи ----------

  const recentEmoji = () => {
    try {
      return JSON.parse(local.get(RECENT_KEY) || "[]");
    } catch {
      return [];
    }
  };

  function renderEmoji() {
    const pane = panes.emoji;
    const scroll = pane.scrollTop;
    pane.replaceChildren();
    const cats = el("div", "emoji-cats");
    pane.append(cats);

    const sections = [];
    const recent = recentEmoji();
    if (recent.length) sections.push({ title: "Недавние", icon: "🕘", list: recent });
    for (const cat of EMOJI) sections.push({ title: cat.title, icon: cat.icon, list: cat.list.split(" ") });

    for (const sec of sections) {
      const box = el("section", "picker-section");
      const grid = el("div", "emoji-grid");
      for (const emoji of sec.list) {
        const b = el("button", "emoji", emoji);
        b.type = "button";
        b.dataset.emoji = emoji;
        grid.append(b);
      }
      box.append(title(sec.title), grid);
      pane.append(box);
      // Кнопка категории сверху прокручивает к её разделу.
      const jump = el("button", "", sec.icon);
      jump.type = "button";
      jump.title = sec.title;
      jump.addEventListener("click", () => pane.scrollTo({ top: box.offsetTop - cats.offsetHeight, behavior: "smooth" }));
      cats.append(jump);
    }
    pane.scrollTop = scroll;
  }

  // Клик по эмодзи вставляет его в текст на место курсора (setRangeText).
  // Событие input нужно, чтобы поле подросло и появилась кнопка «Отправить».
  panes.emoji.addEventListener("click", (e) => {
    const b = e.target.closest("[data-emoji]");
    if (!b) return;
    const emoji = b.dataset.emoji;
    input.setRangeText(emoji, input.selectionStart, input.selectionEnd, "end");
    input.dispatchEvent(new Event("input", { bubbles: true }));
    const recent = [emoji, ...recentEmoji().filter((x) => x !== emoji)].slice(0, RECENT_MAX);
    local.set(RECENT_KEY, JSON.stringify(recent));
    // На телефоне фокус открыл бы клавиатуру поверх панели — там не фокусируем.
    if (!matchMedia("(pointer: coarse)").matches) input.focus();
  });

  // ---------- Стикеры ----------

  // stickerTile — плитка стикера; onDelete — у своих стикеров есть «убрать».
  function stickerTile(st, onDelete) {
    const tile = el("div", "sticker-tile");
    const pick = el("button", "sticker-pick");
    pick.type = "button";
    pick.dataset.ref = st.ref;
    pick.dataset.url = st.url;
    const img = el("img");
    img.src = st.url;
    img.alt = "Стикер";
    img.loading = "lazy";
    pick.append(img);
    tile.append(pick);
    if (onDelete) {
      const del = el("button", "sticker-del");
      del.type = "button";
      del.title = "Убрать из набора";
      del.setAttribute("aria-label", "Убрать стикер из набора");
      del.append(icon("close"));
      del.addEventListener("click", onDelete);
      tile.append(del);
    }
    return tile;
  }

  function renderStickers() {
    const pane = panes.stickers;
    pane.replaceChildren();

    // Свои стикеры и плитка «+», чтобы добавить новый из картинки.
    const mine = el("div", "sticker-grid");
    const add = el("label", "sticker-tile sticker-add");
    add.title = "Добавить свой стикер: картинка PNG, WebP, GIF или JPEG до 5 МБ";
    const file = el("input");
    file.type = "file";
    file.accept = "image/png,image/webp,image/gif,image/jpeg";
    file.hidden = true;
    add.append(icon("plus"), el("span", "", "Добавить"), file);
    file.addEventListener("change", async () => {
      if (!file.files[0]) return;
      const body = new FormData();
      body.append("sticker", file.files[0]);
      file.value = "";
      add.classList.add("is-loading");
      try {
        await post("/stickers", body);
        reload();
      } catch (err) {
        showError(chat, err.message);
        add.classList.remove("is-loading");
      }
    });
    mine.append(add);
    for (const st of data.mine) {
      mine.append(stickerTile(st, async () => {
        if (!confirm("Убрать стикер из вашего набора?")) return;
        try {
          await post(`/stickers/${st.id}/delete`);
          reload();
        } catch (err) {
          showError(chat, err.message);
        }
      }));
    }
    pane.append(title("Мои стикеры"), mine);

    for (const pack of data.packs) {
      const grid = el("div", "sticker-grid");
      for (const st of pack.stickers) grid.append(stickerTile(st));
      pane.append(title(pack.title), grid);
    }
  }

  // Клик по стикеру — сразу отправить.
  panes.stickers.addEventListener("click", (e) => {
    const pick = e.target.closest(".sticker-pick");
    if (!pick) return;
    send({ kind: "sticker", sticker: pick.dataset.ref, preview: pick.dataset.url });
    close();
  });

  // ---------- GIF ----------

  let searchTimer = 0;
  let searchController = null;

  // gifTile — плитка гифки: из GIPHY (картинка-превью) или недавняя (видео/картинка).
  function gifTile(gif) {
    const tile = el("button", "gif-tile");
    tile.type = "button";
    let media;
    if (gif.video) {
      media = el("video");
      media.src = gif.url + "#t=0.1";
      media.muted = true;
      media.loop = true;
      media.playsInline = true;
      media.preload = "metadata";
      // Недавние гифки — видео: играют, пока на них наведена мышь.
      tile.addEventListener("mouseenter", () => media.play().catch(() => {}));
      tile.addEventListener("mouseleave", () => media.pause());
    } else {
      media = el("img");
      media.src = gif.preview || gif.url;
      media.alt = gif.title || "GIF";
      media.loading = "lazy";
      if (gif.width && gif.height) media.style.aspectRatio = `${gif.width} / ${gif.height}`;
    }
    tile.append(media);
    tile.addEventListener("click", () => {
      if (gif.id) send({ kind: "gif", giphy: gif.id, preview: gif.preview });
      else send({ kind: "gif", gifFrom: gif.msg, preview: gif.url, previewVideo: gif.video });
      close();
      reload(); // в «Недавних» появится эта гифка
    });
    return tile;
  }

  function gifGrid(list) {
    const grid = el("div", "gif-grid");
    list.forEach((gif) => grid.append(gifTile(gif)));
    return grid;
  }

  function renderGifs() {
    const pane = panes.gifs;
    pane.replaceChildren();
    const results = el("div", "gif-results");

    if (data.giphy) {
      const box = el("label", "gif-search");
      const field = el("input");
      field.type = "search";
      field.placeholder = "Поиск GIF в GIPHY"; // GIPHY просит, чтобы его было видно
      field.setAttribute("aria-label", "Поиск GIF в GIPHY");
      box.append(icon("search"), field);
      pane.append(box);
      field.addEventListener("input", () => {
        clearTimeout(searchTimer);
        searchTimer = setTimeout(() => search(field.value.trim(), results), SEARCH_DELAY);
      });
      // Enter в поле поиска не должен отправлять форму с сообщением.
      field.addEventListener("keydown", (e) => { if (e.key === "Enter") e.preventDefault(); });
    } else {
      pane.append(el("p", "picker-note",
        "Поиск GIF выключен. Чтобы включить, получите бесплатный ключ на developers.giphy.com " +
        "и запустите сервер с переменной GIPHY_API_KEY — подробнее в README."));
    }

    if (data.recentGifs.length) pane.append(title("Недавние"), gifGrid(data.recentGifs));
    pane.append(results);
    if (data.giphy) {
      search("", results);
      pane.append(el("p", "giphy-credit", "Powered by GIPHY"));
    } else if (!data.recentGifs.length) {
      pane.append(el("p", "picker-note", "Отправленные гифки появятся здесь. Файл .gif можно прикрепить скрепкой."));
    }
  }

  // search ищет гифки на GIPHY; пустой запрос — популярные.
  async function search(query, results) {
    if (searchController) searchController.abort();
    searchController = new AbortController();
    results.replaceChildren(el("p", "picker-note", "Загрузка…"));
    try {
      const res = await fetch("/api/gifs?q=" + encodeURIComponent(query), {
        headers: { Accept: "application/json" },
        signal: searchController.signal,
      });
      const found = await res.json();
      if (!res.ok) throw new Error(found?.error || "Поиск не удался");
      results.replaceChildren(title(query ? "Найдено" : "Популярные"));
      if (found.gifs.length) results.append(gifGrid(found.gifs));
      else results.append(el("p", "picker-note", "Ничего не нашлось"));
    } catch (err) {
      if (err.name !== "AbortError") results.replaceChildren(el("p", "picker-note", err.message));
    }
  }

  // ---------- Сохранить чужой стикер ----------

  // Клик по своему стикеру собеседника (у него есть data-sticker) —
  // предложить сохранить его в свой набор.
  chat.list.addEventListener("click", async (e) => {
    const sticker = e.target.closest(".msg.in .sticker[data-sticker]");
    if (!sticker || !confirm("Добавить этот стикер в ваш набор?")) return;
    try {
      await post("/stickers/save", new URLSearchParams({ ref: sticker.dataset.sticker }));
      showError(chat, "Стикер добавлен в ваш набор", { ok: true });
      reload();
    } catch (err) {
      showError(chat, err.message);
    }
  });
}
