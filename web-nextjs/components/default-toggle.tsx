'use client';

import { useId } from 'react';

export function DefaultToggle({ label, help, checked, disabled, onChange }: {
  label: string;
  help: string;
  checked: boolean;
  disabled: boolean;
  onChange: (checked: boolean) => void;
}) {
  const id = useId();
  return (
    <label className="default-toggle">
      <span id={`${id}-label`}>{label}</span>
      <input type="checkbox" role="switch" checked={checked} onChange={(event) => onChange(event.target.checked)} disabled={disabled} aria-labelledby={`${id}-label`} aria-describedby={`${id}-help`} />
      <span className="default-toggle-track" aria-hidden="true" />
      <small id={`${id}-help`}>{help}</small>
    </label>
  );
}
