// composer.js — поле ввода внизу чата: текст, вложения и отправка.
//
// Как уходит сообщение:
//  1. В ленте сразу появляется «отправляющееся» сообщение (.pending):
//     текст с часиками или карточка файла с кольцом прогресса.
//  2. Форма уходит на сервер через XMLHttpRequest: в отличие от fetch,
//     он сообщает, сколько байт уже отправлено, — это нужно для кольца.
//  3. Сервер отвечает готовым HTML сообщения, и оно встаёт на место
//     «отправляющегося». Если не вышло — сообщение краснеет, а клик
//     по нему отправляет его ещё раз.
// Сообщения уходят строго по очереди, чтобы не перепутался их порядок.
// Если их слишком много подряд и сервер просит подождать (защита от
// спама, см. internal/server/limits.go), очередь ждёт и идёт дальше сама.
import { el, fromHTML, icon } from "./dom.js";
import { formatSize } from "./format.js";
import { appendPending, insertMessages } from "./feed.js";

// ---------- Ошибки ----------

let errorTimer = 0;

// showError показывает ошибку над полем ввода на несколько секунд.
// { ok: true } — это не ошибка, а хорошая новость (зелёная плашка).
export function showError(chat, text, { ok = false } = {}) {
  const form = chat.root.querySelector("#composer");
  let alert = form.querySelector(".composer-alert");
  if (!alert) {
    alert = el("div", "alert composer-alert");
    alert.setAttribute("role", "alert");
    form.prepend(alert);
  }
  alert.classList.toggle("alert--ok", ok);
  alert.textContent = text;
  clearTimeout(errorTimer);
  errorTimer = setTimeout(() => alert.remove(), 6000);
}

// ---------- Отправка ----------

// progressRing рисует кольцо прогресса загрузки (SVG). set(p) — доля 0…1.
function progressRing() {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns, "svg");
  svg.setAttribute("viewBox", "0 0 44 44");
  svg.classList.add("upload-ring");
  const circle = document.createElementNS(ns, "circle");
  circle.setAttribute("cx", "22");
  circle.setAttribute("cy", "22");
  circle.setAttribute("r", "20");
  svg.append(circle);
  // Кольцо — это пунктир из одного штриха длиной в окружность;
  // сдвигая начало штриха (dashoffset), мы открываем нужную часть.
  const length = 2 * Math.PI * 20;
  circle.style.strokeDasharray = String(length);
  const set = (p) => { circle.style.strokeDashoffset = String(length * (1 - p)); };
  set(0.02);
  return { svg, set };
}

// fileLabel — как назвать вложение в «отправляющемся» сообщении.
function fileLabel(message) {
  if (message.kind === "voice") return "Голосовое сообщение";
  if (message.kind === "circle") return "Видеосообщение";
  return message.file.name;
}

// previewMedia — картинка или видео для «отправляющегося» стикера и гифки.
function previewMedia(url, video) {
  const media = el(video ? "video" : "img");
  media.src = url;
  if (video) {
    media.muted = true;
    media.loop = true;
    media.autoplay = true;
    media.playsInline = true;
  }
  return media;
}

// pendingMessage рисует «отправляющееся» сообщение и возвращает
// его элемент и функции для обновления.
function pendingMessage(message) {
  const node = el("div", "msg out pending");
  node.dataset.time = String(Math.floor(Date.now() / 1000));
  const bubble = el("div", "bubble");
  const meta = el("span", "msg-meta");
  meta.append(icon("clock"));

  const pending = { node, meta, cancelled: false, abort: null, setProgress() {}, setStatus() {} };
  // Стикер — без пузыря, сразу картинкой (её адрес знает панель).
  if (message.kind === "sticker") {
    const box = el("div", "sticker");
    box.append(previewMedia(message.preview), meta);
    node.append(box);
    return pending;
  }
  node.append(bubble);
  // Гифка — её превью, пока сервер скачивает или копирует файл.
  if (message.kind === "gif") {
    bubble.classList.add("bubble--gif");
    const box = el("div", "msg-gif");
    box.append(previewMedia(message.preview, message.previewVideo), el("span", "gif-badge", "GIF"));
    bubble.append(box);
  }
  if (message.file) {
    const ring = progressRing();
    const cancel = el("button", "upload-cancel");
    cancel.type = "button";
    cancel.setAttribute("aria-label", "Отменить отправку");
    cancel.append(ring.svg, icon("close"));
    cancel.addEventListener("click", (e) => {
      e.stopPropagation();
      pending.cancelled = true;
      if (pending.abort) pending.abort();
      node.remove();
    });
    const status = el("span", "upload-status", "В очереди…");
    const info = el("div", "upload-info");
    info.append(el("span", "upload-name", fileLabel(message)), status);
    const upload = el("div", "upload");
    upload.append(cancel, info);
    bubble.append(upload);
    const size = formatSize(message.file.size);
    pending.setProgress = (p) => {
      ring.set(Math.max(p, 0.02));
      status.textContent = `${Math.round(p * 100)}% из ${size}`;
    };
    pending.setStatus = (text) => { status.textContent = text; };
  }
  if (message.text) bubble.append(el("div", "msg-text", message.text));
  bubble.append(meta);
  return pending;
}

// MAX_AUTO_WAIT — сколько (мс) можно подождать и отправить сообщение
// заново, если сервер ответил «слишком часто» (429).
const MAX_AUTO_WAIT = 10_000;

// retryDelay — через сколько мс сервер разрешает повторить запрос
// (заголовок Retry-After в секундах; если его нет — через секунду).
function retryDelay(xhr) {
  return (Number(xhr.getResponseHeader("Retry-After")) || 1) * 1000;
}

// formData собирает форму так же, как её отправила бы обычная HTML-форма.
function formData(message) {
  const data = new FormData();
  if (message.text) data.append("text", message.text);
  if (message.kind) data.append("kind", message.kind);
  if (message.duration) data.append("duration", String(message.duration));
  if (message.waveform) data.append("waveform", message.waveform);
  if (message.sticker) data.append("sticker", message.sticker);
  if (message.giphy) data.append("giphy", message.giphy);
  if (message.gifFrom) data.append("gif_from", String(message.gifFrom));
  if (message.file) data.append("file", message.file, message.file.name);
  return data;
}

// createSender возвращает функцию send(message), которая ставит
// сообщение в очередь. message: { text, file, kind, duration, waveform,
// sticker, giphy, gifFrom, preview } — лишние поля просто не заполняются.
// Очередь — цепочка промисов: следующее сообщение начинает отправляться,
// только когда закончилось предыдущее.
function createSender(chat) {
  let queue = Promise.resolve();

  function send(message) {
    const pending = pendingMessage(message);
    appendPending(chat, pending.node);
    queue = queue.then(() => upload(message, pending));
  }

  // upload отправляет одно сообщение. Промис всегда выполняется успешно
  // (ошибки обрабатываются здесь же), чтобы очередь не остановилась.
  function upload(message, pending) {
    if (pending.cancelled) return Promise.resolve();
    return new Promise((resolve) => {
      const xhr = new XMLHttpRequest();
      pending.abort = () => xhr.abort();
      xhr.open("POST", chat.url + "/messages");
      xhr.setRequestHeader("Accept", "application/json");
      xhr.responseType = "json";
      xhr.upload.addEventListener("progress", (e) => {
        if (e.lengthComputable) pending.setProgress(e.loaded / e.total);
      });
      xhr.addEventListener("load", () => {
        const wait = retryDelay(xhr);
        if (xhr.status === 200 && xhr.response?.messages) {
          pending.node.remove();
          const nodes = xhr.response.messages.flatMap((m) => [...fromHTML(m.html).children]);
          insertMessages(chat, nodes);
        } else if (xhr.status === 429 && wait <= MAX_AUTO_WAIT) {
          // Слишком много сообщений подряд (например, выбрали 50 фото):
          // сервер просит подождать секунду-другую. Ждём и отправляем это
          // же сообщение снова — очередь просто идёт медленнее, а человеку
          // ничего делать не нужно. Ждать дольше (новые чаты, лимит
          // загрузок) — уже ошибка, о ней сообщаем как обычно.
          pending.setStatus("Ждём очереди…");
          setTimeout(() => upload(message, pending).then(resolve), wait);
          return;
        } else if (xhr.responseURL && new URL(xhr.responseURL).pathname === "/login") {
          location.href = "/login"; // сессия закончилась
        } else {
          fail(message, pending, xhr.response?.error || `Не удалось отправить (ошибка ${xhr.status})`);
        }
        resolve();
      });
      xhr.addEventListener("error", () => {
        fail(message, pending, "Нет связи с сервером — сообщение не отправлено");
        resolve();
      });
      xhr.addEventListener("abort", resolve);
      pending.setStatus("Отправка…");
      xhr.send(formData(message));
    });
  }

  // fail помечает сообщение неотправленным. Клик по нему — ещё попытка.
  function fail(message, pending, error) {
    showError(chat, error);
    pending.node.classList.add("failed");
    pending.node.title = "Не отправлено. Нажмите, чтобы попробовать ещё раз";
    pending.meta.replaceChildren(icon("alert"));
    pending.setStatus("Не отправлено");
    pending.node.addEventListener("click", () => {
      pending.node.remove();
      send(message);
    }, { once: true });
  }

  return send;
}

// ---------- Поле ввода ----------

// initComposer оживляет форму внизу чата и возвращает функцию send —
// ею же отправляет записи recorder.js.
export function initComposer(chat) {
  const form = chat.root.querySelector("#composer");
  const input = form.querySelector("textarea");
  const picker = form.querySelector("input[type=file]");
  const tray = form.querySelector(".composer-tray");
  const maxSize = Number(form.dataset.maxSize);
  const send = createSender(chat);
  let files = []; // выбранные, но ещё не отправленные: { file, url }

  // refresh обновляет вид формы: есть ли что отправлять (см. is-empty в chat.css).
  const refresh = () => {
    form.classList.toggle("is-empty", !input.value.trim() && files.length === 0);
    tray.hidden = files.length === 0;
    input.placeholder = files.length ? "Подпись" : "Сообщение";
  };

  // autosize — поле растёт вместе с текстом (но не выше max-height из CSS).
  const autosize = () => {
    input.style.height = "auto";
    input.style.height = input.scrollHeight + "px";
  };

  // trayItem — превью выбранного файла с кнопкой «убрать».
  // URL.createObjectURL даёт временную ссылку на файл с диска —
  // так картинку видно ещё до отправки.
  function trayItem(item) {
    const box = el("div", "tray-item");
    box.title = `${item.file.name} · ${formatSize(item.file.size)}`;
    if (item.file.type.startsWith("image/")) {
      const img = el("img");
      img.src = item.url;
      img.alt = "";
      box.append(img);
    } else if (item.file.type.startsWith("video/")) {
      const video = el("video");
      video.src = item.url;
      video.muted = true;
      video.preload = "metadata";
      box.append(video);
    } else {
      box.classList.add("tray-item--file");
      box.append(icon("file"), el("span", "tray-item-name", item.file.name));
    }
    const remove = el("button", "tray-item-remove");
    remove.type = "button";
    remove.setAttribute("aria-label", "Убрать файл");
    remove.append(icon("close"));
    remove.addEventListener("click", () => {
      URL.revokeObjectURL(item.url);
      files = files.filter((f) => f !== item);
      box.remove();
      refresh();
    });
    box.append(remove);
    return box;
  }

  // addFiles добавляет файлы в «лоток» над полем ввода.
  function addFiles(list) {
    for (const file of list) {
      if (file.size > maxSize) {
        showError(chat, `«${file.name}» больше ${formatSize(maxSize)} — такой файл не отправить`);
        continue;
      }
      const item = { file, url: URL.createObjectURL(file) };
      files.push(item);
      tray.append(trayItem(item));
    }
    refresh();
  }

  // Отправка: каждый файл — отдельным сообщением, текст — подписью
  // к последнему (как подпись под альбомом). Без файлов — просто текст.
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    const text = input.value.trim();
    if (!text && !files.length) return;
    files.forEach((item, i) => {
      send({ file: item.file, text: i === files.length - 1 ? text : "" });
      URL.revokeObjectURL(item.url);
    });
    if (!files.length) send({ text });
    files = [];
    tray.replaceChildren();
    input.value = "";
    autosize();
    refresh();
    input.focus();
  });

  input.addEventListener("input", () => {
    autosize();
    refresh();
  });

  // Enter — отправить, Shift+Enter — новая строка. На телефоне (палец —
  // «грубый» указатель) Enter переносит строку, а отправляют кнопкой.
  // isComposing — идёт набор через IME (например, китайский ввод).
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing && !matchMedia("(pointer: coarse)").matches) {
      e.preventDefault();
      form.requestSubmit();
    }
  });

  picker.addEventListener("change", () => {
    addFiles(picker.files);
    picker.value = ""; // чтобы тот же файл можно было выбрать ещё раз
  });

  // Картинка из буфера обмена (Ctrl+V) — как в Telegram.
  input.addEventListener("paste", (e) => {
    if (e.clipboardData?.files.length) {
      e.preventDefault();
      addFiles(e.clipboardData.files);
    }
  });

  // Перетаскивание файлов мышью в окно чата.
  chat.root.addEventListener("dragover", (e) => {
    if (!e.dataTransfer?.types.includes("Files")) return;
    e.preventDefault(); // без этого браузер не разрешит «бросить» файл сюда
    chat.root.classList.add("is-dragging");
  });
  chat.root.addEventListener("dragleave", (e) => {
    if (!chat.root.contains(e.relatedTarget)) chat.root.classList.remove("is-dragging");
  });
  chat.root.addEventListener("drop", (e) => {
    chat.root.classList.remove("is-dragging");
    if (!e.dataTransfer?.files.length) return;
    e.preventDefault(); // иначе браузер откроет файл вместо страницы
    addFiles(e.dataTransfer.files);
  });

  refresh();
  return send;
}
