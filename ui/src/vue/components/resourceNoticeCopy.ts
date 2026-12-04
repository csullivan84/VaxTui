import type { ResourceKind, ResourceStatus } from "../../types";
import type { TranslationKeys } from "../../i18n/types";

type Key = keyof TranslationKeys;

/** Strings for each resource notice: titles (normal, critical), the amount left, the dismiss button. */
export const RESOURCE_NOTICE_COPY: Record<
  ResourceKind,
  { title: [Key, Key]; available: Key; dismiss: Key }
> = {
  disk: {
    title: ["diskSpaceLow", "diskSpaceCritical"],
    available: "diskSpaceRemaining",
    dismiss: "dismissDiskNotice",
  },
  memory: {
    title: ["memoryPressureHigh", "memoryPressureCritical"],
    available: "memoryAvailable",
    dismiss: "dismissMemoryNotice",
  },
};

export function resourceNoticeTitle(status: ResourceStatus): Key {
  return RESOURCE_NOTICE_COPY[status.kind].title[status.critical ? 1 : 0];
}
