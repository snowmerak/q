import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

export function formatCharacterName({ name, role }: { name: string; role?: string }) {
  return role ? `${name} (${role})` : name;
}
