import { state, frameCells, CHECKER } from "./state.js";

export const cv = document.getElementById("cv");
const ctx = cv.getContext("2d");
const board = document.querySelector(".board");
const zoom = document.getElementById("zoom");
const zoomValue = document.getElementById("zoomValue");
const panBtn = document.getElementById("pan");

// Zoom slider is log2 of screen pixels per canvas pixel.
const MAX_ZOOM = 7;
const ZOOM_STEP = .5;

// Backing store long side; CSS scales the element to fit.
const BACKING = 1024;

let fitZoom = true;
let panMode = false;
let spacePan = false;
let panStart = null;
let scale = 16;
let frame = 0;
let laidOut = "";

// One image pixel per cell; paint scales it up onto the visible canvas.
const cellsCanvas = document.createElement("canvas");
const cellsCtx = cellsCanvas.getContext("2d");
let image = null;
let pixels = null;

// Packed the way a Uint32Array over ImageData reads it: alpha, blue, green, red.
function packed(hex) {
  const n = parseInt(hex.slice(1), 16);
  return (0xff000000 | (n & 0xff) << 16 | (n & 0xff00) | n >>> 16) >>> 0;
}

const clampZoom = (v) => Math.max(0, Math.min(MAX_ZOOM, v));

function fitToBoard() {
  const { w, h } = state;
  const cs = getComputedStyle(board);
  const aw = board.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight);
  const ah = board.clientHeight - parseFloat(cs.paddingTop) - parseFloat(cs.paddingBottom);
  const width = fitZoom ? Math.max(1, Math.min(aw, ah * w / h)) : w * 2 ** Number(zoom.value);
  cv.style.width = width + "px";
  cv.style.height = width * h / w + "px";
  if (fitZoom) zoom.value = clampZoom(Math.log2(width / w));
  zoomValue.textContent = Math.round(width / w * 100) + "%";
}

// Any number of changes between two frames cost one repaint.
export function draw() {
  frame ||= requestAnimationFrame(() => { frame = 0; paint(); });
}

// How strongly the previous frame shows through the empty pixels of this one.
const ONION = 0.35;

// Mixes two packed colors channel by channel.
function mixed(over, under, amount) {
  let out = 0xff000000;
  for (const shift of [0, 8, 16]) {
    const a = over >>> shift & 0xff, b = under >>> shift & 0xff;
    out |= Math.round(a * amount + b * (1 - amount)) << shift;
  }
  return out >>> 0;
}

// Fills pixels, one per cell, with ghost showing faintly wherever cells is empty.
export function fillPixels(pixels, cells, ghost, w, h, palette) {
  const colors = palette.map((c) => (c ? packed(c) : 0));
  const checker = CHECKER.map(packed);
  for (let y = 0, k = 0; y < h; y++) {
    for (let x = 0; x < w; x++, k++) {
      const empty = checker[((x >> 1) + (y >> 1)) % 2];
      const i = cells[k];
      pixels[k] = i > 0 ? colors[i] : ghost?.[k] > 0 ? mixed(colors[ghost[k]], empty, ONION) : empty;
    }
  }
}

function paint() {
  const { w, h, palette } = state;
  const playing = state.playing >= 0;
  const cells = (playing && frameCells(state.playing)) || state.cells;
  const preview = playing ? null : state.preview;
  const ghost = state.onion && !playing && state.frameCur > 0 ? state.frames[state.frameCur - 1] : null;
  if (laidOut !== w + "x" + h) {
    laidOut = w + "x" + h;
    fitToBoard();
  }
  scale = Math.max(2, Math.floor(BACKING / Math.max(w, h)));
  // Assigning a canvas size clears it and reallocates, so only when it really changed.
  if (cv.width !== w * scale || cv.height !== h * scale) {
    cv.width = w * scale;
    cv.height = h * scale;
  }
  if (!image || image.width !== w || image.height !== h) {
    cellsCanvas.width = w;
    cellsCanvas.height = h;
    image = cellsCtx.createImageData(w, h);
    pixels = new Uint32Array(image.data.buffer);
  }
  fillPixels(pixels, cells, ghost?.length === cells.length ? ghost : null, w, h, palette);
  cellsCtx.putImageData(image, 0, 0);
  ctx.imageSmoothingEnabled = false;
  ctx.drawImage(cellsCanvas, 0, 0, cv.width, cv.height);
  if (preview) {
    ctx.globalAlpha = 0.6;
    ctx.fillStyle = preview.color > 0 ? palette[preview.color] : CHECKER[0];
    for (const [x, y] of preview.pts) ctx.fillRect(x * scale, y * scale, scale, scale);
    ctx.globalAlpha = 1;
  }
  if (state.gridOn && scale >= 6) drawGridLines(w, h);
}

// Line width is one screen pixel, not one backing pixel, so it survives downscaling.
function drawGridLines(w, h) {
  const shown = cv.getBoundingClientRect().width || cv.width;
  ctx.strokeStyle = "rgba(41,45,39,0.18)";
  ctx.lineWidth = Math.max(1, (w * scale) / shown);
  ctx.beginPath();
  for (let x = 1; x < w; x++) {
    ctx.moveTo(x * scale + .5, 0);
    ctx.lineTo(x * scale + .5, h * scale);
  }
  for (let y = 1; y < h; y++) {
    ctx.moveTo(0, y * scale + .5);
    ctx.lineTo(w * scale, y * scale + .5);
  }
  ctx.stroke();
}

export function cellOf(ev) {
  const r = cv.getBoundingClientRect();
  const x = Math.floor((ev.clientX - r.left) * state.w / r.width);
  const y = Math.floor((ev.clientY - r.top) * state.h / r.height);
  return (x < 0 || x >= state.w || y < 0 || y >= state.h) ? null : [x, y];
}

// Keeps the board's center point fixed across the size change.
function changeZoom(value) {
  const before = cv.getBoundingClientRect();
  const b = board.getBoundingClientRect();
  const rx = (b.left + board.clientWidth / 2 - before.left) / before.width;
  const ry = (b.top + board.clientHeight / 2 - before.top) / before.height;
  fitZoom = false;
  zoom.value = clampZoom(value);
  fitToBoard();
  draw();
  const after = cv.getBoundingClientRect();
  board.scrollLeft += after.left + rx * after.width - b.left - board.clientWidth / 2;
  board.scrollTop += after.top + ry * after.height - b.top - board.clientHeight / 2;
}

function showPan() {
  board.classList.toggle("panning", panMode || spacePan);
  panBtn.setAttribute("aria-pressed", panMode);
}

export function setPanMode(on) {
  panMode = on;
  showPan();
}

export function togglePanMode() {
  setPanMode(!panMode);
}

export function setSpacePan(on) {
  spacePan = on;
  showPan();
}

function startPan(ev) {
  if (!(panMode || spacePan || ev.button === 1)) return;
  ev.preventDefault();
  ev.stopPropagation();
  panStart = { x: ev.clientX, y: ev.clientY, left: board.scrollLeft, top: board.scrollTop, id: ev.pointerId };
  board.setPointerCapture(ev.pointerId);
  board.classList.add("dragging");
}

function movePan(ev) {
  if (!panStart) return;
  ev.preventDefault();
  ev.stopPropagation();
  board.scrollLeft = panStart.left - ev.clientX + panStart.x;
  board.scrollTop = panStart.top - ev.clientY + panStart.y;
}

function endPan() {
  if (panStart && board.hasPointerCapture(panStart.id)) board.releasePointerCapture(panStart.id);
  panStart = null;
  board.classList.remove("dragging");
}

export function initCanvas() {
  zoom.oninput = () => changeZoom(Number(zoom.value));
  document.getElementById("zoomIn").onclick = () => changeZoom(Number(zoom.value) + ZOOM_STEP);
  document.getElementById("zoomOut").onclick = () => changeZoom(Number(zoom.value) - ZOOM_STEP);
  document.getElementById("zoomFit").onclick = () => { fitZoom = true; board.scrollTo(0, 0); fitToBoard(); draw(); };
  panBtn.onclick = togglePanMode;

  // Capture phase: a pan must swallow the event before the canvas paints.
  board.addEventListener("pointerdown", startPan, true);
  board.addEventListener("pointermove", movePan, true);
  board.addEventListener("pointerup", endPan);
  board.addEventListener("pointercancel", endPan);
  addEventListener("blur", () => { spacePan = false; endPan(); showPan(); });

  new ResizeObserver(() => { fitToBoard(); draw(); }).observe(board);
}
