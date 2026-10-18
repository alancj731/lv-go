export type RestaurantBookingDraft = {
  destinationName: string;
  partySize: string;
  reservationName: string;
  preferredTimes: string[];
};

function describeLocalDateTime(value: string): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/.exec(value);
  if (!match) return value;
  const [, year, month, day, hour, minute] = match;
  // Interpret the picker's wall-clock value in the browser's local time zone so the
  // weekday matches the calendar date the user selected.
  const date = new Date(
    Number(year),
    Number(month) - 1,
    Number(day),
    Number(hour),
    Number(minute),
  );
  const monthDay = new Intl.DateTimeFormat("en-US", {
    month: "long",
    day: "numeric",
  }).format(date);
  const weekday = new Intl.DateTimeFormat("en-US", {
    weekday: "long",
  }).format(date);
  const timePart = new Intl.DateTimeFormat("en-US", {
    hour: "numeric",
    minute: "2-digit",
  }).format(date);
  return `${monthDay}, ${weekday} at ${timePart}`;
}

export function validateRestaurantBookingDraft(
  draft: RestaurantBookingDraft,
): string {
  const partySize = Number(draft.partySize);
  if (!Number.isInteger(partySize) || partySize < 1)
    return "Enter a valid party size.";
  if (!draft.reservationName.trim())
    return "Enter the name for the reservation.";
  const times = draft.preferredTimes.map((time) => time.trim()).filter(Boolean);
  if (times.length < 1 || times.length > 3)
    return "Add between one and three preferred times.";
  if (new Set(times).size !== times.length)
    return "Preferred times must be different.";
  return "";
}

export function buildRestaurantBookingInstructions(
  draft: RestaurantBookingDraft,
): string {
  const times = draft.preferredTimes.map((time) => time.trim()).filter(Boolean);
  const destination = draft.destinationName.trim() || "the restaurant";
  const preferences = times
    .map((time, index) => `${index + 1}. ${describeLocalDateTime(time)}`)
    .join("\n");

  return `Call ${destination} to book a table. Start by promptly stating that you are calling to make a reservation; do not begin with small talk or ask whether they can help.

Reservation details:
- Party size: ${Number(draft.partySize)}
- Reservation name: ${draft.reservationName.trim()}
- Preferred times, in priority order:
${preferences}

State each time as a plain date and clock time, such as "September 9, Friday at 7:00 PM"; do not mention time zones. When the restaurant says one of these times is available, choose the highest-priority available option and ask them to book it. Do not ask the restaurant which option it prefers and do not ask again whether an offered preferred time is available.

If none of the preferred times is available, ask for the closest alternatives, but do not book an alternative without the caller's approval. Give the reservation name when it is needed. If the restaurant asks for a phone number, give the caller's callback number from the call context; do not invent one. A clear affirmative response to your direct request to make the reservation counts as confirmation; do not create a repetitive confirmation loop. Once confirmed, recap the restaurant, party size, date, time, and reservation name once as a statement, then thank them and end the call.`;
}
