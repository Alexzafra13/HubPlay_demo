import type { Channel } from "@/api/types";

type Numbered = Pick<Channel, "number" | "number_label">;

/** El número que se enseña: "7", o "0-1" en los de HubPlay TV. */
export const channelNumber = (c: Numbered): string => c.number_label ?? String(c.number);

/** El canal que se marca con las teclas: "7" es el 7 y "01" el 0-1. */
export function channelByDigits<T extends Numbered>(channels: T[], digits: string): T | undefined {
  return (
    channels.find((c) => c.number_label?.replace("-", "") === digits) ??
    channels.find((c) => !c.number_label && c.number === Number.parseInt(digits, 10))
  );
}
