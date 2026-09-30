// theme.js — переключение тем оформления.
//
// Выбор хранится в localStorage: "light" | "dark" | "night" | "system".
// Для конкретной темы на <html> ставится атрибут data-theme, а для
// "system" он убирается, и CSS сам выбирает светлую или тёмную тему
// по настройкам ОС (см. css/themes.css).
// Тема хранится в браузере, а не на сервере: так она работает и до входа
// в аккаунт, и не требует лишних запросов.
import { local } from "./storage.js";

// Ключ в localStorage. Тот же ключ читает мини-скрипт "theme-init"
// в templates/partials/theme.html — меняйте в обоих местах сразу.
const KEY = "theme";

function applyTheme(theme) {
  if (theme === "system") delete document.documentElement.dataset.theme;
  else document.documentElement.dataset.theme = theme;
}

export function initTheme() {
  const options = document.querySelectorAll("[data-theme-value]");
  // Отмечаем галочкой выбранный пункт во всех переключателях на странице.
  const mark = (theme) => options.forEach((o) => o.setAttribute("aria-checked", String(o.dataset.themeValue === theme)));

  options.forEach((option) => {
    option.addEventListener("click", () => {
      const theme = option.dataset.themeValue;
      local.set(KEY, theme);
      applyTheme(theme);
      mark(theme);
    });
  });
  mark(local.get(KEY) || "system");
}
