// The background_model server setting (see server/background_model.go): the
// model for titles, tool installs, Ask Shelley and goal checks.

/** The empty choice, naming the model automatic picks. */
export function automaticBackgroundLabel(automaticName: string): string {
  return automaticName ? `Automatic (${automaticName})` : "Automatic";
}

/** What VoiceOver hears after the setting changes. */
export function backgroundModelAnnouncement(chosenName: string, automaticName: string): string {
  return chosenName
    ? `Background model set to ${chosenName}.`
    : `Background model: ${automaticBackgroundLabel(automaticName)}.`;
}
