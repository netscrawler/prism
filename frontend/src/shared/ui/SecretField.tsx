type Props = {
  path: string;
  label: string;
  required: boolean;
  ariaLabel?: string;
  invalid?: boolean;
  describedBy?: string;
};

// При возврате из BFCache браузер восстанавливает даже несохранённый DOM.
function clearOnPageHide(input: HTMLInputElement | null) {
  if (!input) return;
  const clear = () => {
    input.value = '';
  };
  window.addEventListener('pagehide', clear);
  return () => window.removeEventListener('pagehide', clear);
}

export function SecretField({ path, label, required, ariaLabel, invalid, describedBy }: Props) {
  return (
    <label>
      {label}
      <input
        ref={clearOnPageHide}
        type="password"
        name={path}
        aria-label={ariaLabel}
        aria-invalid={invalid}
        aria-describedby={describedBy}
        autoComplete="new-password"
        spellCheck={false}
        required={required}
      />
    </label>
  );
}
