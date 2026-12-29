export async function exportChart(node: HTMLElement, format: 'png' | 'pdf') {
  const { toBlob } = await import('html-to-image');
  await new Promise(requestAnimationFrame);
  if (!node.isConnected || node.querySelector('[role="status"]')) throw new Error();
  // Таблица значений под графиком может быть раскрыта.
  const values = node.querySelector('details, div:has(> table)');
  const height = values
    ? Math.ceil(values.getBoundingClientRect().top - node.getBoundingClientRect().top)
    : node.offsetHeight;
  const png = await toBlob(node, {
    height,
    filter: (child) => child !== values,
    backgroundColor: getComputedStyle(node.closest('section,dialog')!).backgroundColor,
    pixelRatio: 2,
  });
  if (!png) throw new Error();
  if (format === 'png') return png;
  const { PDFDocument } = await import('pdf-lib');
  const doc = await PDFDocument.create();
  const image = await doc.embedPng(await png.arrayBuffer());
  const { width, height: pageHeight } = image.scale(0.5);
  doc.addPage([width, pageHeight]).drawImage(image, { width, height: pageHeight });
  return new Blob([new Uint8Array(await doc.save())], { type: 'application/pdf' });
}
