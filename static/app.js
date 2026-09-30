// app.js — клиентская логика PetWeb.
// Всё завёрнуто в самовызывающуюся функцию, чтобы не засорять глобальную
// область видимости. Каждая init-функция отвечает за одну возможность
// и молча ничего не делает, если нужных элементов на странице нет.
(() => {
  "use strict";

  // Безопасная обёртка над sessionStorage: в приватном режиме или при
  // заблокированных cookie браузер может бросить исключение.
  const store = {
    get(key) { try { return sessionStorage.getItem(key) || ""; } catch { return ""; } },
    set(key, value) { try { sessionStorage.setItem(key, value); } catch { /* не критично */ } },
  };

  // Создаёт элемент с классом и текстом. textContent (а не innerHTML)
  // гарантирует, что никнейм вида "<script>" выведется как текст (защита от XSS).
  function el(tag, className, text) {
    const node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined) node.textContent = text;
    return node;
  }

  // ---------- Выпадающие меню ----------
  // Любой блок .dropdown с кнопкой [data-dropdown-toggle] и списком
  // .dropdown-menu (меню аккаунта, выбор темы). Кнопка открывает/закрывает
  // свой список, при этом остальные закрываются; клик мимо или Esc — закрывают всё.
  function initDropdowns() {
    const menus = [...document.querySelectorAll(".dropdown-menu")];
    const closeAll = (except) => menus.forEach((m) => { if (m !== except) m.hidden = true; });

    document.querySelectorAll(".dropdown").forEach((dropdown) => {
      const toggle = dropdown.querySelector("[data-dropdown-toggle]");
      const menu = dropdown.querySelector(".dropdown-menu");
      if (!toggle || !menu) return;
      toggle.addEventListener("click", (e) => {
        e.stopPropagation();
        closeAll(menu);
        menu.hidden = !menu.hidden;
        toggle.setAttribute("aria-expanded", String(!menu.hidden));
      });
    });
    document.addEventListener("click", (e) => {
      if (!e.target.closest(".dropdown-menu")) closeAll();
    });
    document.addEventListener("keydown", (e) => {
      if (e.key === "Escape") closeAll();
    });
  }

  // ---------- Темы оформления ----------
  // Выбор хранится в localStorage под ключом "theme":
  // "light" | "dark" | "night" | "system". Для конкретной темы на <html>
  // ставится data-theme, для "system" атрибут убирается, и CSS сам берёт
  // светлую или тёмную тему по настройкам ОС (prefers-color-scheme).
  // Хранение в браузере, а не на сервере: тема работает и до входа,
  // и не требует запроса к серверу.
  function readTheme() {
    try { return localStorage.getItem("theme") || "system"; } catch { return "system"; }
  }

  function applyTheme(theme) {
    if (theme === "system") delete document.documentElement.dataset.theme;
    else document.documentElement.dataset.theme = theme;
  }

  function initTheme() {
    const options = document.querySelectorAll("[data-theme-value]");
    // Отмечаем галочкой выбранный пункт во всех переключателях на странице.
    const mark = (theme) => options.forEach((o) => o.setAttribute("aria-checked", String(o.dataset.themeValue === theme)));

    options.forEach((option) => {
      option.addEventListener("click", () => {
        const theme = option.dataset.themeValue;
        try { localStorage.setItem("theme", theme); } catch { /* тема просто не запомнится */ }
        applyTheme(theme);
        mark(theme);
      });
    });
    mark(readTheme());
  }

  // ---------- Поиск по никнейму ----------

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

  // Перерисовывает список результатов в левой панели.
  function renderResults(list, users, query) {
    list.replaceChildren();
    if (!query) {
      list.append(el("p", "sidebar-hint", "Введите никнейм, чтобы найти людей"));
      return;
    }
    if (users.length === 0) {
      list.append(el("p", "sidebar-hint", "По запросу «" + query + "» никого не нашли"));
      return;
    }
    for (const user of users) {
      const link = el("a", "chat-item");
      link.href = "/u/" + encodeURIComponent(user.nickname);
      // Подсвечиваем того, чей профиль сейчас открыт.
      if (decodeURIComponent(location.pathname).toLowerCase() === "/u/" + user.nickname.toLowerCase()) {
        link.classList.add("active");
      }
      const body = el("div", "chat-item-body");
      body.append(
        el("div", "chat-item-name", user.nickname),
        el("div", "chat-item-sub", user.about || "@" + user.nickname),
      );
      link.append(avatarNode(user), body);
      list.append(link);
    }
  }

  // Живой поиск: запрос уходит через 250 мс после последнего нажатия
  // клавиши (debounce), чтобы не слать запрос на каждую букву.
  // Предыдущий незавершённый запрос отменяется через AbortController,
  // поэтому старый ответ не перетрёт свежий.
  // Текст запроса сохраняется в sessionStorage, чтобы после перехода
  // в профиль список результатов не пропадал.
  function initSearch() {
    const input = document.getElementById("search");
    const list = document.getElementById("results");
    if (!input || !list) return;

    let timer = 0;
    let controller = null;

    async function run() {
      const query = input.value.trim().replace(/^@/, "");
      store.set("search", input.value);
      if (controller) controller.abort();
      if (!query) {
        renderResults(list, [], "");
        return;
      }
      controller = new AbortController();
      try {
        const res = await fetch("/api/search?q=" + encodeURIComponent(query), { signal: controller.signal });
        if (res.redirected) { // сессия истекла — сервер отправил на вход
          location.href = res.url;
          return;
        }
        if (!res.ok) throw new Error("HTTP " + res.status);
        renderResults(list, await res.json(), query);
      } catch (err) {
        if (err.name !== "AbortError") {
          list.replaceChildren(el("p", "sidebar-hint", "Не удалось выполнить поиск, попробуйте ещё раз"));
        }
      }
    }

    input.addEventListener("input", () => {
      clearTimeout(timer);
      timer = setTimeout(run, 250);
    });

    const saved = store.get("search");
    if (saved) {
      input.value = saved;
      run();
    }
  }

  // ---------- Формы ----------

  // Превью аватара: сразу показываем выбранную картинку в круге,
  // ещё до отправки формы. createObjectURL создаёт локальную ссылку на файл.
  function initAvatarPreview() {
    document.querySelectorAll("input[type=file][data-preview]").forEach((input) => {
      const box = document.getElementById(input.dataset.preview);
      if (!box) return;
      input.addEventListener("change", () => {
        const file = input.files[0];
        if (!file) return;
        const img = el("img");
        img.src = URL.createObjectURL(file);
        img.alt = "";
        box.replaceChildren(img);
        // Выбран новый аватар — галочка «удалить текущий» больше не нужна.
        const remove = input.form.querySelector("[name=remove_avatar]");
        if (remove) remove.checked = false;
      });
    });
  }

  // Кнопка «Добавить фото»: форма отправляется сама, как только выбраны файлы.
  function initAutoSubmit() {
    document.querySelectorAll("input[type=file][data-autosubmit]").forEach((input) => {
      input.addEventListener("change", () => {
        if (!input.files.length) return;
        input.form.classList.add("is-loading");
        input.form.submit();
      });
    });
  }

  // Подтверждение перед опасными действиями (удаление фото).
  function initConfirm() {
    document.querySelectorAll("form[data-confirm]").forEach((form) => {
      form.addEventListener("submit", (e) => {
        if (!window.confirm(form.dataset.confirm)) e.preventDefault();
      });
    });
  }

  // Счётчик символов под полем «О себе»: «123 / 500».
  function initCounters() {
    document.querySelectorAll(".counter[data-for]").forEach((counter) => {
      const field = document.getElementById(counter.dataset.for);
      if (!field) return;
      const update = () => { counter.textContent = field.value.length + " / " + field.maxLength; };
      field.addEventListener("input", update);
      update();
    });
  }

  // ---------- Просмотр фотографий ----------
  // Клик по фото (или аватару в профиле) открывает его на весь экран.
  // Стрелки ← → листают, Esc или клик по фону закрывают.
  function initLightbox() {
    const images = [...document.querySelectorAll(".gallery img, .profile-avatar img")];
    if (images.length === 0) return;

    let overlay = null;
    let view = null;
    let index = 0;

    const show = (i) => {
      index = (i + images.length) % images.length; // зацикливаем листание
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
    const button = (className, label, path, onClick) => {
      const b = el("button", className);
      b.type = "button";
      b.setAttribute("aria-label", label);
      b.innerHTML = '<svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><path d="' + path + '"/></svg>';
      b.addEventListener("click", (e) => { e.stopPropagation(); onClick(); });
      return b;
    };

    const open = (i) => {
      overlay = el("div", "lightbox");
      view = el("img");
      view.alt = "";
      overlay.append(view, button("lb-close", "Закрыть", "M6 6l12 12M18 6L6 18", close));
      if (images.length > 1) {
        overlay.append(
          button("lb-prev", "Предыдущее фото", "M15 18l-6-6 6-6", () => show(index - 1)),
          button("lb-next", "Следующее фото", "M9 6l6 6-6 6", () => show(index + 1)),
        );
      }
      overlay.addEventListener("click", (e) => { if (e.target === overlay) close(); });
      document.body.append(overlay);
      document.addEventListener("keydown", onKey);
      show(i);
    };

    images.forEach((img, i) => img.addEventListener("click", () => open(i)));
  }

  initDropdowns();
  initTheme();
  initSearch();
  initAvatarPreview();
  initAutoSubmit();
  initConfirm();
  initCounters();
  initLightbox();
})();
