// main.js — точка входа клиентской части PetWeb.
//
// Подключается в templates/partials/head.html как <script type="module">.
// Модули выполняются после разбора HTML (как defer), у каждого своя
// область видимости, а зависимости подключаются через import.
//
// Каждая init-функция отвечает за одну возможность и молча ничего
// не делает, если нужных элементов на странице нет, поэтому их можно
// вызывать на любой странице.
import { initDropdowns } from "./dropdowns.js";
import { initTheme } from "./theme.js";
import { initSearch } from "./search.js";
import { initForms } from "./forms.js";
import { initPow } from "./pow.js";
import { initLightbox } from "./lightbox.js";
import { initPlayers } from "./players.js";
import { initChat } from "./chat.js";
import { initLive } from "./live.js";

initDropdowns();
initTheme();
initSearch();
initForms();
initPow();
initLightbox();
initPlayers();
initChat();
initLive(); // последним: к моменту подключения к /events все подписчики уже на месте
