export function positionCursor(
  field: HTMLTextAreaElement,
  error: { line: number; column: number },
) {
  const rows = field.value.split('\n');
  const line = Math.max(0, Math.min(error.line - 1, rows.length - 1));
  const offset =
    rows.slice(0, line).reduce((sum, row) => sum + row.length + 1, 0) +
    Math.max(0, Math.min(error.column - 1, rows[line]!.length));
  field.setSelectionRange(offset, offset);
  field.scrollTop = line * parseFloat(getComputedStyle(field).lineHeight) - field.clientHeight / 2;
}
