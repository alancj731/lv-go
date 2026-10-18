'use client';

import { useEffect, useId, useRef, useState } from 'react';
import {
  PHONE_COUNTRIES,
  type PhoneCountry,
  countryForE164,
  formatNational,
  nationalDigits,
  toE164,
  validateNANP,
} from '@/lib/phone';

type Props = {
  label: string;
  /** E.164 value, or '' while the number is incomplete. */
  value: string;
  onChange: (e164: string) => void;
  required?: boolean;
  hint?: string;
};

/**
 * Country selector plus a formatted national number, composed into E.164 for the API.
 *
 * Validation runs through the native constraint API rather than a bespoke error banner, so an
 * invalid number blocks the surrounding <form> submit exactly like `required` does — no changes
 * needed in the parent.
 */
export function PhoneField({ label, value, onChange, required = false, hint }: Props) {
  const inputId = useId();
  const inputRef = useRef<HTMLInputElement>(null);
  const [country, setCountry] = useState<PhoneCountry>(() => countryForE164(value));
  const [digits, setDigits] = useState(() => nationalDigits(value));

  // Resync when the parent replaces the value externally — a form reset after save, or an edit
  // form seeded with an existing contact. Adjusting during render (rather than in an effect) is
  // React's recommended shape for derived state, and comparing the composed output means a
  // partially-typed number is never clobbered mid-keystroke.
  const [lastValue, setLastValue] = useState(value);
  if (value !== lastValue) {
    setLastValue(value);
    if (toE164(digits) !== value) {
      setDigits(nationalDigits(value));
      setCountry(countryForE164(value));
    }
  }

  const message = validateNANP(digits, country);
  const missing = required && digits.length === 0;

  useEffect(() => {
    inputRef.current?.setCustomValidity(message);
  }, [message]);

  const emit = (nextDigits: string, nextCountry: PhoneCountry) => {
    setDigits(nextDigits);
    setCountry(nextCountry);
    onChange(validateNANP(nextDigits, nextCountry) === '' ? toE164(nextDigits) : '');
  };

  return (
    <div className="phone-field" role="group" aria-labelledby={`${inputId}-label`}>
      <span className="phone-field-label" id={`${inputId}-label`}>{label}</span>
      <div className="phone-control">
        <select
          id={`${inputId}-country`}
          value={country}
          onChange={(event) => emit(digits, event.target.value as PhoneCountry)}
          aria-label="Country"
        >
          {PHONE_COUNTRIES.map((option) => (
            <option key={option.value} value={option.value}>{option.label}</option>
          ))}
        </select>
        <input
          id={inputId}
          ref={inputRef}
          type="tel"
          inputMode="tel"
          autoComplete="tel-national"
          required={required}
          value={formatNational(digits)}
          onChange={(event) => emit(nationalDigits(event.target.value), country)}
          placeholder="(204) 291-2022"
          aria-describedby={message || hint ? `${inputId}-help` : undefined}
          aria-invalid={message ? true : undefined}
          aria-label={label}
        />
      </div>
      {message || hint ? (
        <small id={`${inputId}-help`} className={message ? 'field-error' : undefined}>
          {message || hint}
        </small>
      ) : null}
      {/* Keeps the composed value visible for debugging and confirms what will be dialled. */}
      {!message && !missing && digits.length === 10 ? (
        <small className="phone-preview">Will dial {toE164(digits)}</small>
      ) : null}
    </div>
  );
}
