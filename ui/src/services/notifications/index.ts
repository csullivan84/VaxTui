import { initializeFavicon } from "../favicon";
import { registerHandler } from "./handlers";
import { browserNotificationHandler } from "./handlers/browser";
import { soundNotificationHandler, unlockSoundsOnGesture } from "./handlers/sound";
import { setChannelEnabled } from "./preferences";

export { handleNotificationEvent } from "./handlers";
export { sendTestBrowserNotification } from "./handlers/browser";
export { getQuietHours, isChannelEnabled, setChannelEnabled, setQuietHours } from "./preferences";

export function initializeNotifications(): void {
  initializeFavicon();
  registerHandler("browser", browserNotificationHandler);
  registerHandler("sound", soundNotificationHandler);
  unlockSoundsOnGesture();
}

export type BrowserNotificationState = "unsupported" | "granted" | "denied" | "default";

export function getBrowserNotificationState(): BrowserNotificationState {
  if (typeof Notification === "undefined") return "unsupported";
  return Notification.permission;
}

export async function requestBrowserNotificationPermission(): Promise<boolean> {
  if (typeof Notification === "undefined") return false;

  const result = await Notification.requestPermission();
  if (result === "granted") {
    setChannelEnabled("browser", true);
    return true;
  }
  return false;
}
