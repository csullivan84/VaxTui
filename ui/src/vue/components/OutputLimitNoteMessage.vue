<!-- Sub-component of Message.vue. The note the agent loop sends after a reply
     hit the output limit (see recordOutputLimitNote): the reply was discarded
     and the agent was asked to go on in smaller pieces. A user-role message the
     user didn't type, so it renders as a status line like CwdChangeMessage. -->
<template>
  <div
    class="message message-gitinfo msg-cwdchange-container"
    data-testid="message-output-limit-note"
  >
    <span class="msg-cwdchange-icon" aria-hidden="true">✂️</span>
    <span class="msg-cwdchange-text">
      Reply hit the output limit and was discarded; the agent was asked to continue in smaller
      pieces
    </span>
  </div>
</template>
