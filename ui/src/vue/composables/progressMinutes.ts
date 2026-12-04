import { ref, type Ref } from "vue";
import {
  getProgressMinutes,
  progressMinutesLabel,
  setProgressMinutes as persist,
  type ProgressMinutes,
} from "../../services/a11yPreferences";
import { announceA11y } from "../../services/a11yAnnouncer";

// The spoken progress interval, shared by the palette and the screen reader
// preferences so each shows the other's change.
const progressMinutes: Ref<ProgressMinutes> = ref(getProgressMinutes());

export function useProgressMinutes() {
  function setProgressMinutes(value: ProgressMinutes) {
    progressMinutes.value = value;
    persist(value);
    announceA11y(`${progressMinutesLabel(value)}.`);
  }
  return { progressMinutes, setProgressMinutes };
}
