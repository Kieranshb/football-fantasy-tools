// Turns team logos into pixel art in the browser, the way the sports ticker does.

const SIZE = 16; // pixels across

/** Too dark to see on black, so it needs an outline. data is RGBA. */
export function isDark(data: ArrayLike<number>): boolean {
  let visible = 0;
  let dark = 0;
  for (let i = 0; i < data.length; i += 4) {
    if (data[i + 3] < 64) continue;
    visible++;
    if (Math.max(data[i], data[i + 1], data[i + 2]) < 120) dark++; // navy or black, but not a strong red
  }
  return visible > 0 && dark / visible > 0.5;
}

/** Swaps a loaded logo for its pixel version. Shows it as it was if that fails. */
export function pixelate(img: HTMLImageElement): void {
  if (img.dataset.retro) return; // the pixel version loading
  img.dataset.retro = "done";
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = SIZE;
  const ctx = canvas.getContext("2d", { willReadFrequently: true });
  if (!ctx) return;
  ctx.imageSmoothingEnabled = false;
  ctx.drawImage(img, 0, 0, SIZE, SIZE);
  try {
    if (isDark(ctx.getImageData(0, 0, SIZE, SIZE).data)) img.classList.add("outlined");
    img.src = canvas.toDataURL();
  } catch {
    // The logo's site wouldn't let us read it.
  }
}
