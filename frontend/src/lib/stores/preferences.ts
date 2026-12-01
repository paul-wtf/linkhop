import { writable } from 'svelte/store';

const SERVICE_KEY = 'linkhop:preferred';
const AUTO_OPEN_KEY = 'linkhop:auto-open';
const DEEP_LINKS_KEY = 'linkhop:deep-links';
const HIDDEN_KEY = 'linkhop:hidden-services';
const ORDER_KEY = 'linkhop:service-order';

function read(key: string): string | null {
  return typeof localStorage === 'undefined' ? null : localStorage.getItem(key);
}

function write(key: string, value: string | null): void {
  if (typeof localStorage === 'undefined') return;
  if (value === null) localStorage.removeItem(key);
  else localStorage.setItem(key, value);
}

function readList(key: string): string[] {
  const raw = read(key);
  if (!raw) return [];
  try {
    const parsed: unknown = JSON.parse(raw);
    return Array.isArray(parsed) ? parsed.filter((x): x is string => typeof x === 'string') : [];
  } catch {
    return [];
  }
}

function writeList(key: string, value: string[]): void {
  write(key, value.length ? JSON.stringify(value) : null);
}

export const preferredService = writable<string | null>(read(SERVICE_KEY));
export const autoOpen = writable<boolean>(read(AUTO_OPEN_KEY) === '1');
export const useDeepLinks = writable<boolean>(read(DEEP_LINKS_KEY) === '1');
export const hiddenServices = writable<string[]>(readList(HIDDEN_KEY));
export const serviceOrder = writable<string[]>(readList(ORDER_KEY));

preferredService.subscribe((id) => write(SERVICE_KEY, id));
autoOpen.subscribe((on) => write(AUTO_OPEN_KEY, on ? '1' : null));
useDeepLinks.subscribe((on) => write(DEEP_LINKS_KEY, on ? '1' : null));
hiddenServices.subscribe((ids) => writeList(HIDDEN_KEY, ids));
serviceOrder.subscribe((ids) => writeList(ORDER_KEY, ids));
