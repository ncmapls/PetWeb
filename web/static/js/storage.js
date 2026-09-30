// storage.js — безопасный доступ к localStorage и sessionStorage.
//
// В приватном режиме или при заблокированных cookie браузер может
// бросить исключение даже при простом обращении к хранилищу.
// Обёртки ловят его: в худшем случае значение просто не запомнится.

function wrap(getStorage) {
  return {
    get(key) {
      try { return getStorage().getItem(key); } catch { return null; }
    },
    set(key, value) {
      try { getStorage().setItem(key, value); } catch { /* не критично */ }
    },
  };
}

// local — хранится между сессиями браузера (выбранная тема).
export const local = wrap(() => window.localStorage);

// session — живёт до закрытия вкладки (текст в поле поиска).
export const session = wrap(() => window.sessionStorage);
