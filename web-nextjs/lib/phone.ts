/**
 * North American Numbering Plan helpers. The platform dials US and Canadian numbers only, and both
 * share country code +1, so the country selector cannot be inferred from the dial prefix — it is
 * validated against the area code instead.
 */

export type PhoneCountry = 'US' | 'CA';

export const PHONE_COUNTRIES: { value: PhoneCountry; label: string }[] = [
  { value: 'US', label: '🇺🇸 US +1' },
  { value: 'CA', label: '🇨🇦 CA +1' },
];

// Canadian NANP area codes, including the 600/622 non-geographic service codes.
const CANADIAN_AREA_CODES = new Set([
  '204', '226', '236', '249', '250', '263', '289', '306', '343', '354', '365', '367', '368', '382',
  '403', '416', '418', '428', '431', '437', '438', '450', '468', '474', '506', '514', '519', '548',
  '579', '581', '584', '587', '600', '604', '613', '622', '639', '647', '672', '683', '705', '709',
  '742', '753', '778', '780', '782', '807', '819', '825', '867', '873', '879', '902', '905',
]);

// NANP area codes belonging to neither country — mostly Caribbean. US territories (Puerto Rico,
// Guam, USVI, and so on) are deliberately absent because they count as US here.
const OTHER_NANP_AREA_CODES = new Set([
  '242', '246', '264', '268', '284', '345', '441', '473', '649', '658', '664', '721', '758', '767',
  '784', '809', '829', '849', '868', '869', '876',
]);

/** Strips everything except digits, dropping a leading country code of 1 if present. */
export function nationalDigits(input: string): string {
  const digits = input.replace(/\D/g, '');
  const withoutCountry = digits.length > 10 && digits.startsWith('1') ? digits.slice(1) : digits;
  return withoutCountry.slice(0, 10);
}

/** Progressive display formatting: 204 → (204), 204291 → (204) 291, full → (204) 291-2022. */
export function formatNational(digits: string): string {
  const value = nationalDigits(digits);
  if (value.length <= 3) return value;
  if (value.length <= 6) return `(${value.slice(0, 3)}) ${value.slice(3)}`;
  return `(${value.slice(0, 3)}) ${value.slice(3, 6)}-${value.slice(6)}`;
}

/** Composes E.164, or '' when the number is not yet 10 digits. */
export function toE164(digits: string): string {
  const value = nationalDigits(digits);
  return value.length === 10 ? `+1${value}` : '';
}

/** Best-effort country for an existing number, so edit forms open on the right selection. */
export function countryForE164(value: string, fallback: PhoneCountry = 'US'): PhoneCountry {
  const digits = nationalDigits(value);
  if (digits.length !== 10) return fallback;
  return CANADIAN_AREA_CODES.has(digits.slice(0, 3)) ? 'CA' : fallback;
}

/**
 * Returns a validation message, or '' when the number is a valid NANP number for `country`.
 * An empty input returns '' — requiredness is the caller's concern.
 */
export function validateNANP(digits: string, country: PhoneCountry): string {
  const value = nationalDigits(digits);
  if (value.length === 0) return '';
  if (value.length < 10) return 'Enter a 10-digit number, including the area code.';

  const area = value.slice(0, 3);
  const exchange = value.slice(3, 6);
  if (area[0] === '0' || area[0] === '1') return 'Area codes cannot start with 0 or 1.';
  if (exchange[0] === '0' || exchange[0] === '1') return 'The exchange code cannot start with 0 or 1.';

  if (OTHER_NANP_AREA_CODES.has(area)) {
    return `${area} is not a US or Canadian area code.`;
  }
  const isCanadian = CANADIAN_AREA_CODES.has(area);
  if (country === 'CA' && !isCanadian) {
    return `${area} is not a Canadian area code.`;
  }
  if (country === 'US' && isCanadian) {
    return `${area} is a Canadian area code. Choose Canada instead.`;
  }
  return '';
}
