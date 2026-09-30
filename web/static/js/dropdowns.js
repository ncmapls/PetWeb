// dropdowns.js — выпадающие меню (меню аккаунта, выбор темы).
//
// Разметка: блок .dropdown с кнопкой [data-dropdown-toggle] и списком
// .dropdown-menu. Кнопка открывает/закрывает свой список, остальные при
// этом закрываются; клик мимо меню или Esc закрывают всё.
export function initDropdowns() {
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
