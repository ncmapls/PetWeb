// pow-worker.js — решение «задачки» против ботов (proof of work)
// в фоновом потоке браузера (Web Worker), чтобы страница не подвисала,
// пока идёт подсчёт. Запускает его pow.js.
//
// Задачка: найти число n, при котором у SHA-256(nonce + n) первые bits
// бит — нули. Подходящее число попадается примерно раз в 2^bits попыток,
// поэтому перебор занимает заметное время, а проверка у сервера — один
// хэш (internal/pow/pow.go).
//
// SHA-256 посчитан здесь вручную: встроенный crypto.subtle.digest
// асинхронный, и миллион его вызовов шёл бы в разы дольше. Строка
// nonce + n короче 56 байт, значит, помещается в один блок SHA-256,
// и на каждую попытку нужен один проход сжатия — 64 «раунда».
// Нужны только первые 32 бита хэша: в них и считаются нулевые биты.

// K — константы раундов SHA-256 (дробные части кубических корней первых 64 простых чисел).
const K = new Int32Array([
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
  0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
  0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
  0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
  0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
  0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
]);

// H — начальное состояние хэша (дробные части квадратных корней первых 8 простых чисел).
const H = new Int32Array([
  0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
]);

const block = new Uint8Array(64); // один блок: строка, единичный бит, нули и длина
const W = new Int32Array(64);     // «расписание» блока: 16 слов блока и 48 вычисленных

// firstWord считает SHA-256 от блока block и возвращает первые 32 бита хэша.
// Все числа — 32-битные: «| 0» отбрасывает всё, что вылезло за 32 бита,
// а «>>>» — сдвиг без знака. ROTR (циклический сдвиг) — это (x >>> n) | (x << (32 - n)).
function firstWord() {
  for (let i = 0; i < 16; i++) {
    W[i] = (block[4 * i] << 24) | (block[4 * i + 1] << 16) | (block[4 * i + 2] << 8) | block[4 * i + 3];
  }
  for (let i = 16; i < 64; i++) {
    const x = W[i - 15];
    const y = W[i - 2];
    const s0 = ((x >>> 7) | (x << 25)) ^ ((x >>> 18) | (x << 14)) ^ (x >>> 3);
    const s1 = ((y >>> 17) | (y << 15)) ^ ((y >>> 19) | (y << 13)) ^ (y >>> 10);
    W[i] = (W[i - 16] + s0 + W[i - 7] + s1) | 0;
  }
  let a = H[0], b = H[1], c = H[2], d = H[3], e = H[4], f = H[5], g = H[6], h = H[7];
  for (let i = 0; i < 64; i++) {
    const S1 = ((e >>> 6) | (e << 26)) ^ ((e >>> 11) | (e << 21)) ^ ((e >>> 25) | (e << 7));
    const t1 = (h + S1 + ((e & f) ^ (~e & g)) + K[i] + W[i]) | 0;
    const S0 = ((a >>> 2) | (a << 30)) ^ ((a >>> 13) | (a << 19)) ^ ((a >>> 22) | (a << 10));
    const t2 = (S0 + ((a & b) ^ (a & c) ^ (b & c))) | 0;
    h = g;
    g = f;
    f = e;
    e = (d + t1) | 0;
    d = c;
    c = b;
    b = a;
    a = (t1 + t2) | 0;
  }
  return (H[0] + a) | 0;
}

// solve перебирает n = 0, 1, 2… и возвращает первое подходящее (строкой).
function solve(nonce, bits) {
  for (let i = 0; i < nonce.length; i++) block[i] = nonce.charCodeAt(i);
  for (let n = 0; ; n++) {
    const digits = String(n);
    const len = nonce.length + digits.length;
    for (let i = 0; i < digits.length; i++) block[nonce.length + i] = digits.charCodeAt(i);
    // Дополнение по правилам SHA-256: после строки — байт 0x80, потом
    // нули, а в последних байтах блока — длина строки в битах.
    block[len] = 0x80;
    block.fill(0, len + 1, 60);
    const lenBits = len * 8;
    block[60] = lenBits >>> 24;
    block[61] = (lenBits >>> 16) & 0xff;
    block[62] = (lenBits >>> 8) & 0xff;
    block[63] = lenBits & 0xff;
    // Math.clz32 — сколько нулевых бит в начале 32-битного числа.
    if (Math.clz32(firstWord()) >= bits) return digits;
  }
}

// pow.js присылает задачку { nonce, bits } и ждёт в ответ решение.
onmessage = (e) => {
  postMessage(solve(e.data.nonce, e.data.bits));
};
