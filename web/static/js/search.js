// search.js — живой поиск людей по никнейму в левой панели.
//
// Пока в поле что-то введено, вместо списка чатов показываются
// результаты поиска; клик по человеку открывает чат с ним.
// Запрос уходит на /api/search через 250 мс после последнего нажатия
// клавиши (debounce), чтобы не слать запрос на каждую букву.
// Предыдущий незавершённый запрос отменяется через AbortController,
// поэтому старый ответ не перетрёт свежий.
// Текст запроса сохраняется в sessionStorage, чтобы после перехода
// на другую страницу поиск не пропадал.
import { el } from "./dom.js";
import { session } from "./storage.js";

const DEBOUNCE_MS = 250;
const KEY = "search";

// Аватар для строки результата: фото или цветной кружок с буквой.
function avatarNode(user) {
  if (user.avatar) {
    const img = el("img", "avatar");
    img.src = user.avatar;
    img.alt = "";
    return img;
  }
  return el("span", "avatar c" + user.color, user.nickname.charAt(0).toUpperCase());
}

// Перерисовывает список результатов.
function renderResults(list, users, query) {
  list.replaceChildren();
  if (users.length === 0) {
    list.append(el("p", "sidebar-hint", "По запросу «" + query + "» никого не нашли"));
    return;
  }
  for (const user of users) {
    const link = el("a", "chat-item");
    link.href = "/chat/" + encodeURIComponent(user.nickname);
    // Подсвечиваем того, с кем сейчас открыт чат.
    if (decodeURIComponent(location.pathname).toLowerCase() === "/chat/" + user.nickname.toLowerCase()) {
      link.classList.add("active");
    }
    // Человек найден — поиск больше не нужен: в открытом чате слева
    // снова будет список переписок.
    link.addEventListener("click", () => session.set(KEY, ""));
    const body = el("div", "chat-item-body");
    body.append(
      el("div", "chat-item-name", user.nickname),
      el("div", "chat-item-sub", user.about || "@" + user.nickname),
    );
    link.append(avatarNode(user), body);
    list.append(link);
  }
}

export function initSearch() {
  const input = document.getElementById("search");
  const results = document.getElementById("results");
  const dialogs = document.getElementById("dialogs");
  if (!input || !results) return;

  let timer = 0;
  let controller = null;

  // showResults переключает левую панель: результаты поиска или список чатов.
  const showResults = (on) => {
    results.hidden = !on;
    if (dialogs) dialogs.hidden = on;
  };

  async function run() {
    const query = input.value.trim().replace(/^@/, "");
    session.set(KEY, input.value);
    if (controller) controller.abort();
    if (!query) {
      showResults(false);
      return;
    }
    showResults(true);
    controller = new AbortController();
    try {
      const res = await fetch("/api/search?q=" + encodeURIComponent(query), { signal: controller.signal });
      if (res.redirected) { // сессия истекла — сервер отправил на страницу входа
        location.href = res.url;
        return;
      }
      if (!res.ok) throw new Error("HTTP " + res.status);
      renderResults(results, await res.json(), query);
    } catch (err) {
      if (err.name !== "AbortError") {
        results.replaceChildren(el("p", "sidebar-hint", "Не удалось выполнить поиск, попробуйте ещё раз"));
      }
    }
  }

  input.addEventListener("input", () => {
    clearTimeout(timer);
    timer = setTimeout(run, DEBOUNCE_MS);
  });

  const saved = session.get(KEY);
  if (saved) {
    input.value = saved;
    run();
  }
}
