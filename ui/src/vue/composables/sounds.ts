import { ref, type Ref } from "vue";
import { isChannelEnabled, setChannelEnabled } from "../../services/notifications";
import {
  playSound,
  SOUND_NAMES,
  type SoundKind,
} from "../../services/notifications/handlers/sound";
import { announceA11y } from "../../services/a11yAnnouncer";

// The sound channel's on/off, shared by the command palette and the
// Notifications dialog. Turning it on is a user gesture, which lets audio start.
const soundsEnabled: Ref<boolean> = ref(isChannelEnabled("sound"));

export function useSounds() {
  function setSoundsEnabled(on: boolean) {
    soundsEnabled.value = on;
    setChannelEnabled("sound", on);
    announceA11y(on ? "Sounds on: done, error, and waiting on you." : "Sounds off.");
    if (on) playSound("done");
  }
  function testSound(kind: SoundKind) {
    announceA11y(`${SOUND_NAMES[kind]} sound.`);
    playSound(kind);
  }
  return { soundsEnabled, setSoundsEnabled, testSound };
}
