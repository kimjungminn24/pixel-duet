export const DIGITS = "0123456789abcdefghijklmnopqrstuvw";

export const CHECKER = ["#e5e5e5", "#cccccc"];

export const SPRITE_NAME = /^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$/;

export const DEFAULT_PALETTE = [null,
  "#000000", "#222034", "#45283c", "#663931", "#8f563b", "#df7126", "#d9a066", "#eec39a",
  "#fbf236", "#99e550", "#6abe30", "#37946e", "#4b692f", "#524b24", "#323c39", "#3f3f74",
  "#306082", "#5b6ee1", "#639bff", "#5fcde4", "#cbdbfc", "#ffffff", "#9badb7", "#847e87",
  "#696a6a", "#595652", "#76428a", "#ac3232", "#d95763", "#d77bba", "#8f974a", "#8a6f30",
];

export const state = {
  w: 32,
  h: 32,
  loaded: false,                   // true once the server has sent a canvas
  cells: new Uint8Array(32 * 32),  // palette index per pixel, row-major
  paused: false,
  palette: [...DEFAULT_PALETTE],
  color: 9,
  tool: "pen",
  gridOn: false,
  preview: null,                   // {color, pts} while dragging a shape
  frames: [],                      // cells of every frame; the entry for the current one is stale, use frameCells
  frameCur: 0,                     // index into frames of the frame being drawn on
  fps: 8,
  onion: false,
  playing: -1,                     // frame shown by the preview, or -1 when it is stopped
};

export function cellsOf(w, h, grid) {
  const cells = new Uint8Array(w * h);
  const rows = grid.split("\n");
  for (let y = 0; y < h; y++) {
    const row = rows[y] || "";
    for (let x = 0; x < w; x++) {
      cells[y * w + x] = Math.max(0, DIGITS.indexOf(row[x] || "0"));
    }
  }
  return cells;
}

// The live cells for the frame being drawn on, the fetched copy for any other.
export function frameCells(i) {
  return i === state.frameCur ? state.cells : state.frames[i];
}

export function setGrid(w, h, grid) {
  state.w = w;
  state.h = h;
  state.cells = cellsOf(w, h, grid);
  state.loaded = true;
}

function digitRows(cells) {
  let text = "";
  for (let y = 0; y < state.h; y++) {
    for (let x = 0; x < state.w; x++) text += DIGITS[cells[y * state.w + x]];
    text += "\n";
  }
  return text;
}

// Every frame as digit rows with a blank line between frames, the form sprite files are saved in.
export function filmText() {
  const count = Math.max(1, state.frames.length);
  return Array.from({ length: count }, (_, i) => digitRows(frameCells(i) ?? state.cells)).join("\n");
}

// A patch from the server: each run is digits going right from x,y.
export function applyRuns(runs) {
  for (const { x, y, cells } of runs) {
    for (let i = 0; i < cells.length; i++) {
      if (inCanvas(x + i, y)) state.cells[y * state.w + x + i] = Math.max(0, DIGITS.indexOf(cells[i]));
    }
  }
}

export function paintCells(color, pts) {
  for (const [x, y] of pts) {
    if (inCanvas(x, y)) state.cells[y * state.w + x] = color;
  }
}

export function inCanvas(x, y) {
  return x >= 0 && x < state.w && y >= 0 && y < state.h;
}

export function digitAt(x, y) {
  return inCanvas(x, y) ? state.cells[y * state.w + x] : 0;
}
