<!-- Vue port of components/ConversationDrawer.tsx. The conversation
     list/search/group/archive/rename/tags/delete/drafts sidebar. PRESERVES
     EXACTLY the e2e + i18n contract: classes .drawer/.drawer.open,
     .conversation-item/.active, .conversation-title, .conversation-group,
     .conversation-group-label; aria-labels come from i18n t() keys
     ("Open conversations", "Group conversations", closeConversations,
     collapseSidebar, searchConversations, clearSearch, newConversation, plus
     archive/restore/delete_/rename/editTags/removeTag/cancel). Reuses
     utils/conversationSort, utils/tildify, vue/utils/openInNewTab.

     NOTE: the App-level `.backdrop` element lives in App.tsx / the parent
     (ChatInterface), not here — mirroring the React component which renders
     only the drawer.

     Public API (consumed by ChatInterface):
       Props:
         isOpen: boolean
         isCollapsed: boolean
         conversations: ConversationWithState[]
         currentConversationId: string | null
         viewedConversation?: Conversation | null
         showActiveTrigger?: number   // increment to switch back to active view
         messageSentTrigger?: number  // increment after sending in the current chat
       Emits:
         (e: "close"): void                         // onClose
         (e: "toggle-collapse"): void               // onToggleCollapse
         (e: "select-conversation", c: Conversation): void   // onSelectConversation
         (e: "new-conversation"): void              // onNewConversation
         (e: "removed", id: string, next?: Conversation | null): void  // archived or deleted
         (e: "unarchived", c: Conversation): void   // onConversationUnarchived
         (e: "renamed", c: Conversation): void      // onConversationRenamed
         (e: "open-herds"): void -->
<template>
  <div
    ref="drawerRef"
    :class="`drawer ${isOpen ? 'open' : ''} ${isCollapsed ? 'collapsed' : ''}${selectionMode ? ' selection-mode' : ''}`"
    :role="isOpen && isMobileDrawer() ? 'dialog' : undefined"
    :aria-modal="isOpen && isMobileDrawer() ? 'true' : undefined"
    :aria-label="isOpen && isMobileDrawer() ? 'Conversations' : undefined"
    :tabindex="isOpen && isMobileDrawer() ? -1 : undefined"
    @keydown="handleDrawerKeydown"
  >
    <!-- Header -->
    <div class="drawer-header">
      <h2 ref="drawerTitleRef" class="app-bar-title drawer-title">
        {{ showArchived ? t("archived") : t("conversations") }}
      </h2>
      <a
        v-if="!showArchived && !isCollapsed"
        class="herds-nav-link"
        href="/herds"
        :aria-label="herdsLinkLabel(herdAttentionCount)"
        @click.prevent="emit('open-herds')"
      >
        Herds
        <span v-if="herdAttentionCount" class="herds-nav-badge" aria-hidden="true">{{
          herdAttentionCount
        }}</span>
      </a>
      <div class="drawer-header-actions">
        <!-- Search toggle button -->
        <Button
          ref="searchToggleRef"
          :class="`btn-icon${searchToolbarActive ? ' search-toggle-active' : ''}`"
          text
          severity="secondary"
          :aria-label="t('searchConversations')"
          v-tooltip.top="searchTooltip"
          @click="toggleSearch"
        >
          <svg fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path
              stroke-linecap="round"
              stroke-linejoin="round"
              :stroke-width="2"
              d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z"
            />
          </svg>
        </Button>
        <!-- Group by button -->
        <div v-if="!showArchived" ref="groupMenuRef" class="group-by-wrapper">
          <Button
            :class="`btn-icon${groupBy !== 'none' ? ' group-by-active' : ''}`"
            text
            severity="secondary"
            :aria-label="t('groupConversations')"
            aria-haspopup="menu"
            :aria-expanded="groupMenuOpen"
            v-tooltip.top="t('groupConversations')"
            @click="groupMenuOpen = !groupMenuOpen"
          >
            <svg fill="none" stroke="currentColor" viewBox="0 0 24 24">
              <path
                stroke-linecap="round"
                stroke-linejoin="round"
                :stroke-width="2"
                d="M19 11H5m14 0a2 2 0 012 2v6a2 2 0 01-2 2H5a2 2 0 01-2-2v-6a2 2 0 012-2m14 0V9a2 2 0 00-2-2M5 11V9a2 2 0 012-2m0 0V5a2 2 0 012-2h6a2 2 0 012 2v2M7 7h10"
              />
            </svg>
          </Button>
          <div
            v-if="groupMenuOpen"
            class="group-by-menu"
            role="menu"
            aria-label="Conversation grouping and sorting"
          >
            <button
              v-for="value in groupByOptions"
              :key="value"
              :class="`group-by-menu-item${groupBy === value ? ' active' : ''}`"
              role="menuitemradio"
              :aria-checked="groupBy === value"
              @click="
                handleGroupByChange(value);
                groupMenuOpen = false;
              "
            >
              {{ groupByLabel(value) }}
            </button>
            <div class="group-by-menu-separator" />
            <button class="group-by-menu-item" role="menuitem" @click="resortConversations">
              <svg
                fill="none"
                stroke="currentColor"
                viewBox="0 0 24 24"
                class="group-by-menu-icon"
                aria-hidden="true"
              >
                <path
                  stroke-linecap="round"
                  stroke-linejoin="round"
                  :stroke-width="2"
                  d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15"
                />
              </svg>
              {{ t("resortNow") }}
            </button>
          </div>
        </div>
        <!-- New conversation button -->
        <Button
          v-if="!showArchived"
          class="btn-icon"
          text
          severity="secondary"
          :aria-label="t('newConversation')"
          v-tooltip.top="t('newConversation')"
          @click="onNewConversationClick"
        >
          <svg fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path
              stroke-linecap="round"
              stroke-linejoin="round"
              :stroke-width="2"
              d="M12 4v16m8-8H4"
            />
          </svg>
        </Button>
        <Button
          class="btn-icon hide-on-desktop"
          text
          severity="secondary"
          :aria-label="t('closeConversations')"
          @click="emit('close')"
        >
          <svg fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path
              stroke-linecap="round"
              stroke-linejoin="round"
              :stroke-width="2"
              d="M6 18L18 6M6 6l12 12"
            />
          </svg>
        </Button>
        <!-- Collapse button - desktop only -->
        <Button
          class="btn-icon show-on-desktop-only"
          text
          severity="secondary"
          :aria-label="t('collapseSidebar')"
          v-tooltip.top="t('collapseSidebar')"
          @click="emit('toggle-collapse')"
        >
          <svg fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path
              stroke-linecap="round"
              stroke-linejoin="round"
              :stroke-width="2"
              d="M11 19l-7-7 7-7m8 14l-7-7 7-7"
            />
          </svg>
        </Button>
      </div>
    </div>

    <ServerReachability />
    <p v-if="rowError" class="error-line drawer-error" role="alert">
      {{ rowError }}
      <button type="button" class="text-button" @click="dismissRowError">{{ t("dismiss") }}</button>
    </p>
    <div
      v-if="groupBy === 'daily'"
      class="drawer-day-filter"
      data-testid="conversation-day-filter"
      role="group"
      aria-label="Daily, by last-touched date"
    >
      <button
        type="button"
        class="drawer-day-arrow"
        aria-label="Previous day"
        data-testid="day-previous"
        @click="pageDay(-1)"
      >
        <svg fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
          <path
            stroke-linecap="round"
            stroke-linejoin="round"
            stroke-width="2"
            d="M15 18l-6-6 6-6"
          />
        </svg>
      </button>
      <button
        type="button"
        ref="dayButtonRef"
        class="drawer-day-label"
        title="Choose a day"
        :aria-label="`Choose day: ${selectedDayLabel}, ${chatCount(shownChatCount)}`"
        aria-haspopup="dialog"
        :aria-expanded="dayCalendarOpen"
        @click="dayCalendarRef?.toggle($event)"
      >
        <span class="drawer-day-date">{{ selectedDayLabel }}</span>
        <span class="drawer-day-count">{{ shownChatCount }}</span>
      </button>
      <button
        type="button"
        class="drawer-day-arrow"
        aria-label="Next day"
        data-testid="day-next"
        :disabled="!canPageForward"
        @click="pageDay(1)"
      >
        <svg fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
          <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 18l6-6-6-6" />
        </svg>
      </button>
      <button
        v-if="!selectedDayIsToday"
        type="button"
        class="drawer-day-today"
        @click="chooseDay(shiftLocalDay(new Date(), 0))"
      >
        Today
      </button>
      <button
        type="button"
        class="drawer-day-close"
        aria-label="Turn off Daily"
        v-tooltip.top="'Turn off Daily'"
        @click="turnOffDaily"
      >
        <svg fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
          <path
            stroke-linecap="round"
            stroke-linejoin="round"
            stroke-width="2"
            d="M6 18L18 6M6 6l12 12"
          />
        </svg>
      </button>
    </div>
    <Popover
      ref="dayCalendarRef"
      :pt="{
        root: {
          class: 'drawer-day-calendar',
          role: 'dialog',
          'aria-label': 'Choose last-touched day',
        },
      }"
      @show="onDayCalendarShow"
      @hide="onDayCalendarHide"
    >
      <DatePicker
        :model-value="selectedDay"
        :max-date="shiftLocalDay(new Date(), 0)"
        inline
        :pt="{
          dayCell: ({ context }: DayCellContext) => ({
            'aria-label': calendarDayLabel(context.date),
          }),
        }"
        @date-select="chooseDay($event)"
      >
        <template #date="{ date }">
          <span
            class="drawer-calendar-date"
            :title="`${chatCount(calendarDayCount(date))} last touched`"
          >
            <span class="drawer-calendar-day-number" aria-hidden="true">{{ date.day }}</span>
            <span class="drawer-calendar-activity" aria-hidden="true">
              <span v-if="calendarDayCount(date) > 0" class="drawer-calendar-count">
                {{ calendarDayCount(date) }}
              </span>
            </span>
            <span class="sr-only">{{ calendarDayLabel(date) }}</span>
          </span>
        </template>
        <template #footer>
          <Button
            class="drawer-calendar-today"
            label="Today"
            text
            size="small"
            @click="chooseDay(shiftLocalDay(new Date(), 0))"
          />
        </template>
      </DatePicker>
    </Popover>

    <!-- Search/filter shell. Text and committed filter pills share one
         wrapping editor; the filter actions stay directly underneath it. -->
    <div v-if="searchOpen" ref="searchWrapRef" class="drawer-search">
      <div class="drawer-search-shell">
        <div class="drawer-search-row">
          <svg
            class="drawer-search-icon"
            fill="none"
            stroke="currentColor"
            viewBox="0 0 24 24"
            width="16"
            height="16"
          >
            <path
              stroke-linecap="round"
              stroke-linejoin="round"
              :stroke-width="2"
              d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z"
            />
          </svg>
          <div class="drawer-query-with-activity">
            <span v-if="activityFilter" class="conversation-query-editor drawer-activity-token">
              <span class="conversation-query-token" data-conversation-query-token="activity">
                <span class="conversation-query-token-prefix">{{ activityFilter.mode }}:</span>
                <span class="conversation-query-token-value">{{ activityFilter.label }}</span>
                <button
                  type="button"
                  class="conversation-query-token-delete"
                  :aria-label="`Remove activity filter, ${activityFilter.spoken}`"
                  @click="removeActivityToken"
                />
              </span>
            </span>
            <ConversationQueryEditor
              ref="queryEditorRef"
              v-model="searchQuery"
              :placeholder="t('searchOrTagPlaceholder')"
              :ariaLabelText="t('searchConversations')"
              @keydown="onSearchKeyDown"
              @structured-edit-change="activeStructuredEdit = $event"
            />
          </div>
          <button
            v-if="searchQuery.trim()"
            type="button"
            class="drawer-search-clear"
            :aria-label="t('clearSearch')"
            v-tooltip.top="t('clearSearch')"
            @click="clearSearch"
          >
            ✕
          </button>
        </div>
      </div>
      <ConversationBulkActions
        v-if="selectionMode"
        :selected="selectedConversations"
        :all="selectableConversations"
        :all-selected="allSelected"
        :archived-only="showArchived"
        :busy="bulkBusy"
        :apply-tags="applyBulkTags"
        @toggle-all="toggleSelectAll"
        @cancel="cancelSelectionAndSay"
        @archive="archiveSelection"
      />
      <div v-else class="drawer-filter-actions">
        <button
          ref="activityTriggerRef"
          type="button"
          class="drawer-filter-action drawer-activity-trigger"
          :class="{ 'drawer-filter-action-on': parsedQuery.unreadOnly || activityFilter }"
          aria-haspopup="dialog"
          :aria-expanded="activityOpen"
          :aria-label="activityTriggerLabel"
          data-testid="activity-filter"
          @click="activityPopover?.toggle($event)"
        >
          Activity <i class="pi pi-angle-down" aria-hidden="true" />
        </button>
        <span
          v-if="multipleParticipantsAvailable"
          class="drawer-filter-action-wrap"
          v-tooltip.top="addUserFilterTooltip"
        >
          <button
            type="button"
            class="drawer-filter-action"
            aria-label="Add user filter"
            :disabled="currentOfferedUsers.length === 0"
            @click="startUserFilter"
          >
            @ user
          </button>
        </span>
        <button
          type="button"
          class="drawer-filter-action"
          aria-label="Add tag filter"
          @click="startTagFilter"
        >
          # tag
        </button>
        <button
          v-if="isSearching && askShelleyEnabled"
          ref="enhanceButtonRef"
          type="button"
          class="drawer-filter-action drawer-search-shelley"
          :disabled="enhanceDisabled"
          title="Open a search conversation with AI. Provider billing applies."
          aria-describedby="drawer-ask-shelley-cost"
          data-testid="ask-shelley"
          @click="openEnhancement"
        >
          Ask Shelley
        </button>
        <span v-if="isSearching && askShelleyEnabled" id="drawer-ask-shelley-cost" class="sr-only">
          Opens a search chat with AI. Provider billing applies.
        </span>
        <span class="drawer-filter-result-count" :aria-label="`${shownChatCount} results`">
          {{ shownChatCount }}
        </span>
        <Button
          ref="selectButtonRef"
          class="btn-icon"
          icon="pi pi-list-check"
          text
          severity="secondary"
          aria-label="Select conversations"
          v-tooltip.top="'Select conversations'"
          data-testid="start-selection"
          @click="startSelection"
        />
      </div>
      <Popover
        ref="activityPopover"
        :pt="{
          root: { class: 'drawer-bulk-popover', role: 'dialog', 'aria-label': 'Activity filters' },
        }"
        @show="onActivityShow"
        @hide="onActivityHide"
      >
        <div ref="activityPanelRef">
          <label class="drawer-activity-unread">
            <input
              type="checkbox"
              data-testid="unread-toggle"
              :checked="parsedQuery.unreadOnly"
              @change="toggleUnreadFilter"
            />
            Unread or working
          </label>
          <button
            type="button"
            class="tag-filter-option"
            :aria-pressed="activityFilter === null"
            @click="chooseActivity(null)"
          >
            Any time
          </button>
          <div
            v-for="mode in ['active', 'inactive'] as const"
            :key="mode"
            role="group"
            :aria-label="mode === 'active' ? 'Active within' : 'Inactive for'"
          >
            <div class="text-secondary drawer-activity-heading" aria-hidden="true">
              {{ mode === "active" ? "Active" : "Inactive" }}
            </div>
            <button
              v-for="period in activityPeriods"
              :key="period.days"
              type="button"
              class="tag-filter-option"
              :aria-pressed="activityFilter?.mode === mode && activityFilter.days === period.days"
              :aria-label="activitySpoken(mode, period)"
              @click="chooseActivity(activityChoice(mode, period))"
            >
              {{ mode === "active" ? period.recent : `${period.short}+` }}
            </button>
          </div>
        </div>
      </Popover>
      <div v-if="bulkStatus" class="drawer-bulk-status" data-testid="bulk-status">
        <span>{{ bulkStatus }}</span>
        <Button
          v-if="bulkUndo"
          ref="undoButtonRef"
          label="Undo"
          text
          size="small"
          severity="secondary"
          v-aria-disabled="bulkBusy"
          @click="undoBulk"
        />
      </div>
      <p v-if="enhanceError" ref="enhanceErrorRef" role="alert" data-testid="ask-shelley-error">
        {{ enhanceError }}
      </p>
      <!-- Tag dropdown. Opens on a `tag:` term, listing only tags carried by
           conversations still on screen, each with the count it would leave —
           so a suggestion can never lead to an empty list. -->
      <div
        v-if="tagMenuOpen"
        class="tag-filter-menu"
        data-testid="tag-filter-panel"
        role="listbox"
        @mousedown.prevent
      >
        <div v-if="visibleOfferedTags.length > 0" class="tag-filter-options scrollable">
          <button
            v-for="(offer, i) in visibleOfferedTags"
            :key="offer.tag"
            type="button"
            role="option"
            :aria-selected="i === highlightIndex"
            :class="`tag-filter-option${i === highlightIndex ? ' highlighted' : ''}`"
            :data-testid="offer.untagged ? 'tag-filter-untagged-option' : 'tag-filter-option'"
            :data-tag="offer.tag"
            @mousemove="highlightIndex = i"
            @click="chooseTerm(offer.term)"
          >
            <span
              :class="`tag-filter-option-name${offer.untagged ? ' tag-filter-option-untagged' : ''}`"
            >
              <span v-if="!offer.untagged" class="conversation-tag-hash">#</span>{{ offer.tag }}
            </span>
            <span class="tag-filter-option-count">{{ offer.count }}</span>
          </button>
        </div>
        <div v-else class="tag-filter-menu-empty">
          {{ activeTagPrefix ? t("noMatchingTags") : t("noTagsToNarrow") }}
        </div>
      </div>
      <div
        v-else-if="userMenuOpen"
        class="tag-filter-menu"
        data-testid="user-filter-panel"
        role="listbox"
        @mousedown.prevent
      >
        <div v-if="visibleOfferedUsers.length > 0" class="tag-filter-options scrollable">
          <button
            v-for="(offer, i) in visibleOfferedUsers"
            :key="offer.email"
            type="button"
            role="option"
            :aria-selected="i === highlightIndex"
            :class="`tag-filter-option${i === highlightIndex ? ' highlighted' : ''}`"
            data-testid="user-filter-option"
            @mousemove="highlightIndex = i"
            @click="chooseUser(offer.term)"
          >
            <span class="tag-filter-option-name">{{ offer.email }}</span>
            <span class="tag-filter-option-count">{{ offer.count }}</span>
          </button>
        </div>
        <div v-else class="tag-filter-menu-empty">
          {{ activeUserPrefix?.trim() ? "No matching users" : "No more users to add" }}
        </div>
      </div>
    </div>

    <!-- Conversations list -->
    <div class="drawer-body scrollable">
      <div class="sr-only" role="status" aria-live="polite" aria-atomic="true">
        {{ searchAnnouncement }}
      </div>
      <p v-if="searchOpen && chapterError && !searchError" role="alert">{{ chapterError }}</p>
      <div
        v-if="isSearching && searching && searchResults === null"
        class="text-secondary drawer-empty-state"
      >
        <p>{{ t("searching") }}</p>
      </div>
      <div v-else-if="isSearching && searchError" role="alert" class="drawer-empty-state">
        <p>{{ searchError }}</p>
        <Button text :label="t('retry')" @click="refreshSearchResults" />
      </div>
      <div
        v-else-if="loadingArchived && showArchived && !isSearching"
        class="text-secondary drawer-empty-state"
      >
        <p>{{ t("loading") }}</p>
      </div>
      <div
        v-else-if="emptiedByTagFilter"
        class="text-secondary drawer-empty-state"
        data-testid="tag-filter-empty"
      >
        <p>{{ t("noConversationsMatchTags") }}</p>
        <Button
          class="drawer-empty-state-action"
          severity="secondary"
          size="small"
          data-testid="tag-filter-empty-clear"
          @click="clearTagFilter"
        >
          {{ t("clearTagFilter") }}
        </Button>
      </div>
      <div
        v-else-if="emptiedByParticipantFilter"
        class="text-secondary drawer-empty-state"
        data-testid="participant-filter-empty"
      >
        <p>{{ t("noSearchResults") }}</p>
        <Button
          class="drawer-empty-state-action"
          severity="secondary"
          size="small"
          @click="clearParticipantFilter"
        >
          Show all conversations
        </Button>
      </div>
      <div
        v-else-if="parsedQuery.unreadOnly && displayedConversations.length === 0"
        class="text-secondary drawer-empty-state"
        data-testid="unread-filter-empty"
      >
        <p>No unread or working conversations</p>
        <Button
          class="drawer-empty-state-action"
          severity="secondary"
          size="small"
          @click="clearUnreadFromEmptyState"
        >
          Clear unread filter
        </Button>
      </div>
      <div
        v-else-if="selectedDay && displayedConversations.length === 0"
        class="text-secondary drawer-empty-state"
        data-testid="day-filter-empty"
      >
        <p>No matching chats for {{ selectedDayLabel }}.</p>
      </div>
      <div
        v-else-if="displayedConversations.length === 0"
        class="text-secondary drawer-empty-state"
      >
        <p>
          {{
            isSearching
              ? t("noSearchResults")
              : showArchived
                ? t("noArchivedConversations")
                : t("noConversationsYet")
          }}
        </p>
        <p v-if="!showArchived && !isSearching" class="text-sm drawer-empty-state-hint">
          {{ t("startNewToGetStarted") }}
        </p>
      </div>
      <div v-else-if="groupedConversations" class="conversation-list">
        <div v-for="[key, group] in groupedConversations" :key="key" class="conversation-group">
          <button class="conversation-group-header" @click="toggleGroup(key)">
            <svg
              fill="none"
              stroke="currentColor"
              viewBox="0 0 24 24"
              class="conversation-group-chevron"
              :style="{ transform: collapsedGroups.has(key) ? 'rotate(-90deg)' : 'rotate(0deg)' }"
            >
              <path
                stroke-linecap="round"
                stroke-linejoin="round"
                :stroke-width="2"
                d="M19 9l-7 7-7-7"
              />
            </svg>
            <span class="conversation-group-label" :title="groupTitle(key, group)">
              {{ group.label }}
            </span>
            <span class="conversation-group-count">{{ group.conversations.length }}</span>
          </button>
          <template v-if="!collapsedGroups.has(key)">
            <ConversationRow
              v-for="conv in group.conversations"
              :key="conv.conversation_id"
              :conversation="conv"
            />
          </template>
        </div>
      </div>
      <div v-else-if="cacheActiveTopLevelRows" class="conversation-list">
        <div
          v-for="conv in stableTopLevelConversations"
          v-show="displayedConversationIds.has(conv.conversation_id)"
          :key="conv.conversation_id"
          class="conversation-row-cache"
        >
          <ConversationRow :conversation="conv" />
        </div>
      </div>
      <div v-else class="conversation-list">
        <ConversationRow
          v-for="conv in displayedConversations"
          :key="conv.conversation_id"
          :conversation="conv"
        />
      </div>
    </div>

    <!-- Footer with archived toggle -->
    <div class="drawer-footer">
      <Button
        class="drawer-footer-button"
        severity="secondary"
        @click="showArchived = !showArchived"
      >
        <svg fill="none" stroke="currentColor" viewBox="0 0 24 24" class="drawer-icon-size">
          <path
            v-if="showArchived"
            stroke-linecap="round"
            stroke-linejoin="round"
            :stroke-width="2"
            d="M11 15l-3-3m0 0l3-3m-3 3h8M3 12a9 9 0 1118 0 9 9 0 01-18 0z"
          />
          <path
            v-else
            stroke-linecap="round"
            stroke-linejoin="round"
            :stroke-width="2"
            d="M5 8h14M5 8a2 2 0 110-4h14a2 2 0 110 4M5 8v10a2 2 0 002 2h10a2 2 0 002-2V8m-9 4h4"
          />
        </svg>
        <span>{{ showArchived ? t("backToConversations") : t("viewArchived") }}</span>
      </Button>
    </div>

    <ContextMenu
      ref="contextMenuRef"
      :model="contextMenuItems"
      :aria-label="t('actions')"
      :pt="{ root: { class: 'drawer-actions-menu', 'data-testid': 'conversation-context-menu' } }"
      @hide="onContextMenuHide"
    />
  </div>
</template>

<script setup lang="ts">
import { vAriaDisabled } from "../utils/ariaDisabled";
import { computed, nextTick, onUnmounted, provide, ref, shallowRef, watch } from "vue";
import type {
  Conversation,
  ConversationWithParticipants,
  ConversationWithState,
} from "../../types";
import { api } from "../../services/api";
import { announceA11y } from "../../services/a11yAnnouncer";
import { useI18n } from "../composables/i18n";
import {
  sortConversationsByBucket,
  maxBucket,
  applyStableOrder,
  applyStableKeyOrder,
  neighborAfterRemoval,
} from "../../utils/conversationSort";
import { tildifyPath } from "../../utils/tildify";
import { isImeComposing } from "../../utils/imeComposing";
import { filterConversationsByDay, shiftLocalDay } from "../../utils/conversationDayFilter";
import {
  compareParticipantGroupKeys,
  filterConversationsByParticipantQuery,
  hasMultiParticipantConversation,
  hasOtherParticipant,
  participantGroupKey,
  participantGroupLabel,
} from "../../utils/conversationParticipantFilter";
import {
  clearConversationQueryText,
  omitStructuredQueryEdit,
  type ActiveStructuredQueryEdit,
} from "../../utils/conversationQuery";
import { handleModifiedNavClick } from "../utils/openInNewTab";
import { COMPOSER_ROW_ID } from "../../utils/composerRow";
import ConversationRow from "./ConversationDrawerRow.vue";
import ConversationQueryEditor from "./ConversationQueryEditor.vue";
import ConversationBulkActions from "./ConversationBulkActions.vue";
import ServerReachability from "./ServerReachability.vue";
import Button from "primevue/button";
import ContextMenu from "primevue/contextmenu";
import type { MenuItem } from "primevue/menuitem";
import DatePicker from "primevue/datepicker";
import Popover from "primevue/popover";
import { DrawerCtxKey, type GroupBy, parseTags } from "./conversationDrawerShared";
import { workingConversationIds } from "../../utils/workingConversations";
import type { EphemeralTerminal } from "./terminalTypes";
import {
  UNTAGGED_TERM,
  compareTagGroupKeys,
  completeTermInQuery,
  filterConversationsByQuery,
  formatTagTerm,
  formatUserTerm,
  matchTags,
  offeredTags,
  parseSearchQuery,
  queryHasTagFilter,
  rankExactMatchFirst,
  removeTagFromQuery,
  removeUnattributedFromQuery,
  removeUntaggedFromQuery,
  removeUserFromQuery,
  startFilterTermInQuery,
  tagGroupKey,
  tagGroupLabel,
  tagMatchesQuery,
  toggleTagInQuery,
  toggleUnreadInQuery,
} from "../../utils/tagFilter";
import type { OfferedTag, ParsedQuery } from "../../utils/tagFilter";
import { perfCount } from "../../utils/perf";
import {
  focusMessageInputAfterSelection,
  focusMessageInputIfUnfocused,
} from "../../utils/focusMessageInput";
import { errorMessage } from "../../utils/errorMessage";
import { focusInPlace } from "../../utils/focusInPlace";
import { herdsLinkLabel } from "../../utils/herdAttention";
import { useHerdAttention } from "../composables/herdAttention";
import { useFeatureFlag } from "../composables/featureFlags";
import {
  mergeChapterResults,
  scoreChapterIndex,
  type ChapterIndex,
} from "../../utils/chapterSearch";

const { count: herdAttentionCount } = useHerdAttention();
const props = defineProps<{
  isOpen: boolean;
  isCollapsed: boolean;
  conversations: ConversationWithState[];
  // All live terminals, used to badge conversations that have more than one
  // terminal pinned to them.
  ephemeralTerminals: EphemeralTerminal[];
  currentConversationId: string | null;
  viewedConversation?: Conversation | null;
  showActiveTrigger?: number;
  markUnread: (id: string) => Promise<void>;
  messageSentTrigger?: number;
}>();

const emit = defineEmits<{
  (e: "open"): void;
  (e: "close"): void;
  (e: "toggle-collapse"): void;
  (e: "select-conversation", c: Conversation): void;
  (e: "new-conversation"): void;
  (e: "removed", id: string, next?: Conversation | null): void;
  (e: "unarchived", c: Conversation): void;
  (e: "renamed", c: Conversation): void;
  (e: "open-herds"): void;
}>();

const drawerRef = ref<HTMLElement | null>(null);
function isMobileDrawer() {
  return window.matchMedia("(max-width: 767px)").matches;
}
let drawerInvoker: HTMLElement | null = null;

function drawerFocusables() {
  return Array.from(
    drawerRef.value?.querySelectorAll<HTMLElement>(
      'button:not([disabled]), [href], input:not([disabled]), [tabindex]:not([tabindex="-1"])',
    ) || [],
  ).filter((el) => el.offsetParent !== null);
}

function handleDrawerKeydown(event: KeyboardEvent) {
  // Selection mode is the innermost layer Escape peels from a row.
  if (event.key === "Escape" && selectionMode.value && !event.defaultPrevented) {
    event.preventDefault();
    cancelSelectionAndSay();
    return;
  }
  if (!props.isOpen || !isMobileDrawer()) return;
  if (event.key === "Escape") {
    // An inner layer (search dropdown, query text, rename) already took this
    // Escape; the drawer closes only once nothing inside it is left to peel.
    if (event.defaultPrevented) return;
    event.preventDefault();
    emit("close");
    void nextTick(() => drawerInvoker?.focus());
    return;
  }
  if (event.key !== "Tab") return;
  const focusable = drawerFocusables();
  if (focusable.length === 0) {
    event.preventDefault();
    drawerRef.value?.focus();
    return;
  }
  const first = focusable[0];
  const last = focusable[focusable.length - 1];
  if (event.shiftKey && document.activeElement === first) {
    event.preventDefault();
    last.focus();
  } else if (!event.shiftKey && document.activeElement === last) {
    event.preventDefault();
    first.focus();
  }
}

watch(
  () => props.isOpen,
  (open, wasOpen) => {
    if (!isMobileDrawer()) return;
    if (open && !wasOpen) {
      drawerInvoker = document.activeElement as HTMLElement | null;
      void nextTick(() => {
        const first = drawerFocusables()[0];
        if (first) first.focus();
        else drawerRef.value?.focus();
      });
    }
  },
);

const { t } = useI18n();
const rowError = ref("");
const drawerTitleRef = ref<HTMLElement | null>(null);
// Dismiss removes the button under focus; land on the drawer's heading instead of <body>.
function dismissRowError() {
  rowError.value = "";
  if (drawerTitleRef.value) focusInPlace(drawerTitleRef.value);
}

// --- URL / modified-click helpers ---
function conversationUrl(conversation: Conversation): string | null {
  if (!conversation.slug) return null;
  return `/c/${conversation.slug}`;
}
function handleModifiedClick(e: MouseEvent, conversation: Conversation): boolean {
  if (!(e.metaKey || e.ctrlKey || e.shiftKey)) return false;
  const url = conversationUrl(conversation);
  if (!url) return false;
  e.preventDefault();
  e.stopPropagation();
  window.open(url, "_blank", "noopener");
  return true;
}
function handleAuxClick(e: MouseEvent, conversation: Conversation) {
  if (e.button !== 1) return;
  const url = conversationUrl(conversation);
  if (!url) return;
  e.preventDefault();
  e.stopPropagation();
  window.open(url, "_blank", "noopener");
}

// --- State ---
const showArchived = ref(false);
const archivedConversations = ref<ConversationWithParticipants[]>([]);
const loadingArchived = ref(false);
const searchQuery = ref("");
const searchOpen = ref(false);
const searchToggleRef = ref<{ $el?: HTMLElement } | null>(null);
interface ActivityPeriod {
  days: number;
  short: string;
  recent: string;
  long: string;
}
type ActivityMode = "active" | "inactive";
interface ActivityFilter {
  mode: ActivityMode;
  days: number;
  label: string;
  spoken: string;
}
const activityFilter = ref<ActivityFilter | null>(null);
const activityPopover = ref<InstanceType<typeof Popover> | null>(null);
const activityTriggerRef = ref<HTMLButtonElement | null>(null);
const activityPanelRef = ref<HTMLElement | null>(null);
const activityOpen = ref(false);
const activityPeriods: ActivityPeriod[] = [
  { days: 1, short: "1d", recent: "Past day", long: "a day" },
  { days: 7, short: "1w", recent: "Past week", long: "a week" },
  { days: 30, short: "1mo", recent: "Past month", long: "a month" },
];
function activitySpoken(mode: ActivityMode, period: ActivityPeriod): string {
  return mode === "active"
    ? `Active in the ${period.recent.toLowerCase()}`
    : `Inactive for ${period.long} or more`;
}
function activityChoice(mode: ActivityMode, period: ActivityPeriod): ActivityFilter {
  return {
    mode,
    days: period.days,
    label: mode === "active" ? `<${period.short}` : `${period.short}+`,
    spoken: activitySpoken(mode, period),
  };
}
const activityTriggerLabel = computed(() => {
  const on = [
    parsedQuery.value.unreadOnly ? "unread or working" : "",
    activityFilter.value?.spoken.toLowerCase() ?? "",
  ].filter(Boolean);
  return on.length ? `Activity filters: ${on.join(", ")}` : "Activity filters";
});
// True when it also ended selection mode, for the caller to say so.
function setActivity(filter: ActivityFilter | null): boolean {
  activityFilter.value = filter;
  activityPopover.value?.hide();
  tagMenuConversationSnapshot.value = null;
  return cancelSelection();
}
function chooseActivity(filter: ActivityFilter | null) {
  const ended = setActivity(filter);
  announceA11y(
    withSelectionEnded(
      ended,
      filter ? `Activity filter: ${filter.spoken}.` : "Activity filter: any time.",
    ),
  );
}
// The token's delete button goes with it; land in the search field.
function removeActivityToken() {
  announceA11y(withSelectionEnded(setActivity(null), "Activity filter removed."));
  void nextTick(() => queryEditorRef.value?.focusEnd());
}
// The popover opens with focus on its first control and gives focus back to
// the Activity button when it closes, unless focus already moved on purpose.
async function onActivityShow() {
  activityOpen.value = true;
  await nextTick();
  activityPanelRef.value?.querySelector<HTMLElement>("input, button")?.focus();
}
function onActivityHide() {
  activityOpen.value = false;
  const active = document.activeElement;
  if (!active || active === document.body || activityPanelRef.value?.contains(active)) {
    activityTriggerRef.value?.focus();
  }
}
const selectionMode = ref(false);
const selectionIds = ref(new Set<string>());
const bulkBusy = ref(false);
const bulkStatus = ref("");
const bulkUndo = shallowRef<(() => Promise<void>) | null>(null);
const selectButtonRef = ref<{ $el?: HTMLElement } | null>(null);
const undoButtonRef = ref<{ $el?: HTMLElement } | null>(null);
let lastSelectionId: string | null = null;
function startSelection() {
  editingId.value = null;
  tagEditorId.value = null;
  pendingDeleteId.value = null;
  contextMenuId.value = null;
  selectionMode.value = true;
  announceA11y(
    "Selection mode. Space or Enter selects a conversation; Shift selects a range of unfolded rows. Escape leaves.",
  );
  void nextTick(() => firstVisibleRow()?.focus());
}
// Silent; true when it left selection mode. The status region holds one
// message, so a caller that speaks folds "Selection cancelled." into its own.
function cancelSelection(): boolean {
  if (bulkBusy.value || !selectionMode.value) return false;
  selectionMode.value = false;
  selectionIds.value = new Set();
  lastSelectionId = null;
  return true;
}
function withSelectionEnded(ended: boolean, text: string): string {
  return ended ? `Selection cancelled. ${text}` : text;
}
// The list under the selection changed (typing, Archived, folding a group).
function cancelSelectionOnListChange() {
  if (cancelSelection()) announceA11y("Selection cancelled.");
}
// The first row on screen: rows inside folded groups stay in the DOM.
function firstVisibleRow(): HTMLElement | undefined {
  return [
    ...(drawerRef.value?.querySelectorAll<HTMLElement>(".conversation-list .conversation-item") ??
      []),
  ].find((row) => row.getClientRects().length > 0);
}
function focusLost(): boolean {
  const active = document.activeElement;
  return !active || active === document.body || !active.isConnected;
}
function cancelSelectionAndSay() {
  if (bulkBusy.value) return;
  // Only the bulk bar goes away; a row or the search field keeps focus.
  const active = document.activeElement;
  const lost = !active || active === document.body || !!active.closest(".drawer-bulk-actions");
  cancelSelection();
  announceA11y("Selection cancelled.");
  if (lost) void nextTick(() => selectButtonRef.value?.$el?.focus());
}
function toggleSelection(event: MouseEvent | KeyboardEvent, conversation: Conversation) {
  if (bulkBusy.value || !selectableIds.value.has(conversation.conversation_id)) return;
  const id = conversation.conversation_id;
  const next = new Set(selectionIds.value);
  const ordered = flatVisualOrder.filter((c) => selectableIds.value.has(c.conversation_id));
  const from = ordered.findIndex((c) => c.conversation_id === lastSelectionId);
  const to = ordered.findIndex((c) => c.conversation_id === id);
  if (event.shiftKey && from >= 0 && to >= 0) {
    ordered
      .slice(Math.min(from, to), Math.max(from, to) + 1)
      .forEach((c) => next.add(c.conversation_id));
  } else if (next.has(id)) next.delete(id);
  else next.add(id);
  selectionIds.value = next;
  lastSelectionId = id;
}
function toggleSelectAll() {
  if (bulkBusy.value) return;
  selectionIds.value = allSelected.value ? new Set() : new Set(selectableIds.value);
}
// The row's checked state is spoken by the row itself; the running count is
// not, so say it whenever it changes.
watch(
  () => selectionIds.value.size,
  (count, before) => {
    if (selectionMode.value && count !== before) announceA11y(`${count} selected.`);
  },
);
const selectedDay = ref<Date | null>(null);
const dayCalendarRef = ref<InstanceType<typeof Popover> | null>(null);
const dayCalendarOpen = ref(false);
const selectedDayIsToday = computed(
  () => selectedDay.value?.getTime() === shiftLocalDay(new Date(), 0).getTime(),
);
const canPageForward = computed(
  () => selectedDay.value !== null && selectedDay.value < shiftLocalDay(new Date(), 0),
);
const selectedDayLabel = computed(() => {
  const day = selectedDay.value;
  if (!day) return "";
  if (selectedDayIsToday.value) return "Today";
  if (day.getTime() === shiftLocalDay(new Date(), -1).getTime()) return "Yesterday";
  return day.toLocaleDateString(undefined, {
    weekday: "short",
    month: "short",
    day: "numeric",
    ...(day.getFullYear() !== new Date().getFullYear() ? { year: "numeric" } : {}),
  });
});

function selectDay(day: Date | null) {
  selectedDay.value = day;
  dayCalendarRef.value?.hide();
  filterMenuDismissed.value = true;
  tagMenuConversationSnapshot.value = null;
}

function pageDay(offset: -1 | 1) {
  chooseDay(shiftLocalDay(selectedDay.value ?? new Date(), offset));
}

function chatCount(n: number): string {
  return `${n} ${n === 1 ? "chat" : "chats"}`;
}

// A day the user picked: say which day it is and how many chats it holds,
// since the day button no longer speaks its own changes.
async function chooseDay(day: Date) {
  selectDay(day);
  await nextTick();
  // Today and Next day vanish or disable at today; keep focus in the bar.
  const active = document.activeElement as HTMLButtonElement | null;
  if (!active || active === document.body || active.disabled) dayButtonRef.value?.focus();
  const count = shownChatCount.value;
  announceA11y(
    count === 0
      ? `No matching chats for ${selectedDayLabel.value}.`
      : `${selectedDayLabel.value}, ${chatCount(count)}.`,
  );
}

const dayButtonRef = ref<HTMLButtonElement | null>(null);
interface DayCellContext {
  context: { date: { year: number; month: number; day: number } };
}

function calendarDayLabel(date: { year: number; month: number; day: number }): string {
  const day = new Date(date.year, date.month, date.day).toLocaleDateString(undefined, {
    weekday: "long",
    month: "long",
    day: "numeric",
  });
  return `${day}, ${chatCount(calendarDayCount(date))}`;
}

// The calendar opens with focus on the chosen day so arrow keys move through
// the grid at once; closing it returns focus to the day button unless focus
// already moved somewhere else on purpose.
async function onDayCalendarShow() {
  dayCalendarOpen.value = true;
  await nextTick();
  document
    .querySelector<HTMLElement>('.drawer-day-calendar .p-datepicker-calendar span[tabindex="0"]')
    ?.focus();
}

function onDayCalendarHide() {
  dayCalendarOpen.value = false;
  const active = document.activeElement;
  if (!active || active === document.body || active.closest(".drawer-day-calendar")) {
    dayButtonRef.value?.focus();
  }
}

const searchTooltip = computed(() => ({
  value: t("searchConversations"),
  disabled: window.matchMedia("(hover: none), (pointer: coarse)").matches,
}));
const queryEditorRef = ref<InstanceType<typeof ConversationQueryEditor> | null>(null);
const activeStructuredEdit = ref<ActiveStructuredQueryEdit | null>(null);
// The server's full-text hits; searchResults adds conversations whose
// chapter titles match.
const ftsResults = ref<ConversationWithState[] | null>(null);
const searchResults = computed(() =>
  ftsResults.value === null
    ? null
    : mergeChapterResults<ConversationWithState>(
        ftsResults.value,
        props.conversations.filter((c) => !c.parent_conversation_id),
        chapterScores.value,
      ),
);
// Chapters, behind the conversation-chapters flag: the index loads when
// search opens and again when a conversation is indexed while it is open.
const chaptersEnabled = useFeatureFlag("conversation-chapters");
const chapterIndex = ref<ChapterIndex>({});
const chapterError = ref<string | null>(null);
const chapterScores = computed(() =>
  chaptersEnabled.value
    ? scoreChapterIndex(chapterIndex.value, searchText.value)
    : new Map<string, number>(),
);
let chapterSeq = 0;
async function loadSearchChapters() {
  const mine = ++chapterSeq;
  if (!searchOpen.value || !chaptersEnabled.value) {
    chapterIndex.value = {};
    chapterError.value = null;
    return;
  }
  try {
    const index = await api.getConversationChapterIndex();
    if (mine !== chapterSeq) return;
    chapterIndex.value = index;
    chapterError.value = null;
  } catch (error) {
    if (mine !== chapterSeq) return;
    chapterError.value = error instanceof Error ? error.message : String(error);
  }
}
function onChaptersUpdated() {
  if (searchOpen.value) void loadSearchChapters();
}
window.addEventListener("shelley-chapters-updated", onChaptersUpdated);
const searching = ref(false);
const searchError = ref<string | null>(null);
const enhancing = ref(false);
const enhanceError = ref<string | null>(null);
let enhanceController: AbortController | null = null;
const askShelleyEnabled = useFeatureFlag("ask-shelley-search");
const enhanceButtonRef = ref<HTMLButtonElement | null>(null);
const enhanceErrorRef = ref<HTMLElement | null>(null);
const enhanceDisabled = computed(
  () =>
    enhancing.value ||
    searching.value ||
    searchResults.value === null ||
    !!searchError.value ||
    !searchText.value.trim(),
);
function stopEnhancement() {
  enhanceController?.abort();
  enhanceController = null;
  enhancing.value = false;
}
function clearEnhancement() {
  stopEnhancement();
  enhanceError.value = null;
}
async function openEnhancement() {
  if (enhanceDisabled.value) return;
  const query = searchText.value.trim();
  announceA11y(`Asking Shelley about ${query}.`);
  emit("close");
  const controller = new AbortController();
  enhanceController = controller;
  enhanceError.value = null;
  enhancing.value = true;
  try {
    const result = await api.startSearchChat(
      query,
      controller.signal,
      displayedConversations.value,
    );
    if (!controller.signal.aborted) {
      emit("select-conversation", result.conversation);
      focusMessageInputAfterSelection();
    }
  } catch (err) {
    if (!controller.signal.aborted) {
      enhanceError.value = err instanceof Error ? err.message : String(err);
      emit("open");
      // The drawer comes back with the failure; land on it, not where focus was.
      await nextTick();
      if (enhanceErrorRef.value) focusInPlace(enhanceErrorRef.value);
    }
  } finally {
    if (enhanceController === controller) {
      enhanceController = null;
      enhancing.value = false;
    }
  }
}
watch([searchQuery, showArchived], clearEnhancement);
let searchTimeout: ReturnType<typeof setTimeout> | null = null;
let searchSeq = 0;
let searchController: AbortController | null = null;
const SEARCH_DEBOUNCE_MS = 80;
const editingId = ref<string | null>(null);
const editingSlug = ref("");
const tagEditorId = ref<string | null>(null);
const tagInput = ref("");
const tagEditorRef = ref<HTMLElement | null>(null);
const tagInputRef = ref<HTMLInputElement | null>(null);
const expandedSubagents = ref<Set<string>>(new Set());
const groupBy = ref<GroupBy>(
  (() => {
    const stored = localStorage.getItem("shelley-group-by");
    return stored === "cwd" ||
      stored === "git_repo" ||
      stored === "tag" ||
      stored === "participants" ||
      stored === "daily"
      ? stored
      : "none";
  })(),
);
if (groupBy.value === "daily") selectedDay.value = shiftLocalDay(new Date(), 0);
const collapsedGroups = ref<Set<string>>(new Set());
const groupMenuOpen = ref(false);
const resortKey = ref(0);
const seenIds = ref<Set<string> | null>(null);
const copiedConvId = ref<string | null>(null);
const pendingDeleteId = ref<string | null>(null);
const pendingDeleteRef = ref<HTMLElement | null>(null);
const groupMenuRef = ref<HTMLElement | null>(null);
// Tag filter (see utils/tagFilter.ts). The selection is parsed out of the
// search query, which is the single source of truth.
const parsedQuery = computed(() =>
  parseSearchQuery(
    activeStructuredEdit.value
      ? omitStructuredQueryEdit(searchQuery.value, activeStructuredEdit.value)
      : searchQuery.value,
  ),
);
const selectedTags = computed(() => parsedQuery.value.tags);
const selectedUsers = computed(() => parsedQuery.value.users);
const searchText = computed(() => parsedQuery.value.text);
const activeTagPrefix = computed(() =>
  activeStructuredEdit.value
    ? activeStructuredEdit.value.kind === "tag"
      ? activeStructuredEdit.value.prefix
      : null
    : parsedQuery.value.activeTagPrefix,
);
const activeUserPrefix = computed(() =>
  activeStructuredEdit.value
    ? activeStructuredEdit.value.kind === "user"
      ? activeStructuredEdit.value.prefix
      : null
    : parsedQuery.value.activeUserPrefix,
);
const currentUserEmail = window.__SHELLEY_INIT__?.user_email;
const activeParticipantConversations = computed(() =>
  props.conversations.filter((conversation) => !conversation.parent_conversation_id),
);
// Multiplayer capability is read off the active list alone: archived rows and
// search hits arrive asynchronously and would otherwise flip the participant
// UI (and the seed watcher below) on and off as the user browses. Without a
// current email, a conversation that itself has several participants is
// evidence enough to show badges and the user picker.
const multipleParticipantsAvailable = computed(
  () =>
    hasOtherParticipant(activeParticipantConversations.value, currentUserEmail) ||
    hasMultiParticipantConversation(activeParticipantConversations.value),
);
// "Group by participants" is offered only when some conversation actually has
// several participants; a list of disjoint single-user conversations has
// nothing to group by.
const groupByOptions = computed<GroupBy[]>(() =>
  hasMultiParticipantConversation(activeParticipantConversations.value)
    ? ["none", "cwd", "git_repo", "tag", "daily", "participants"]
    : ["none", "cwd", "git_repo", "tag", "daily"],
);
let participantDefaultsSeeded = false;
watch(
  multipleParticipantsAvailable,
  (available) => {
    if (!available || participantDefaultsSeeded || !currentUserEmail?.trim()) return;
    participantDefaultsSeeded = true;
    if (searchQuery.value !== "") return;
    searchQuery.value = `${formatUserTerm(currentUserEmail)} `;
  },
  { immediate: true },
);
const structuredFiltersActive = computed(
  () =>
    selectedUsers.value.length > 0 ||
    parsedQuery.value.includeUnattributed ||
    parsedQuery.value.unreadOnly ||
    queryHasTagFilter(parsedQuery.value),
);
const searchToolbarActive = computed(
  () => searchOpen.value || structuredFiltersActive.value || searchText.value.trim() !== "",
);
const highlightIndex = ref(0);
const searchWrapRef = ref<HTMLElement | null>(null);
const renameInputRef = ref<HTMLInputElement | null>(null);
let copyTimeout: ReturnType<typeof setTimeout> | null = null;

// Stable-order refs (mirror React useRef).
let topOrder: string[] = [];
let archivedOrder: string[] = [];
let subagentOrder: Record<string, string[]> = {};
let groupOrder: Record<string, string[]> = {};
let groupKeysOrder: string[] = [];
let flatVisualOrder: Conversation[] = [];
let lastResortKey = 0;
const draftLabelsPinned: Record<string, number> = {};

function resetOrderRefsForResort() {
  if (lastResortKey !== resortKey.value) {
    topOrder = [];
    archivedOrder = [];
    subagentOrder = {};
    groupOrder = {};
    groupKeysOrder = [];
    lastResortKey = resortKey.value;
  }
}

// --- Outside-click handlers (attached only while their popover is open) ---
function onGroupMenuOutside(e: MouseEvent) {
  if (groupMenuRef.value && !groupMenuRef.value.contains(e.target as Node)) {
    groupMenuOpen.value = false;
  }
}
watch(groupMenuOpen, (open) => {
  if (open) document.addEventListener("mousedown", onGroupMenuOutside);
  else document.removeEventListener("mousedown", onGroupMenuOutside);
});

function onPendingDeleteOutside(e: MouseEvent) {
  if (pendingDeleteRef.value && !pendingDeleteRef.value.contains(e.target as Node)) {
    pendingDeleteId.value = null;
  }
}
watch(pendingDeleteId, (id) => {
  if (id) document.addEventListener("mousedown", onPendingDeleteOutside);
  else document.removeEventListener("mousedown", onPendingDeleteOutside);
});

function onTagEditorOutside(e: MouseEvent) {
  const target = e.target as Node;
  if (tagEditorRef.value && tagEditorRef.value.contains(target)) return;
  // The tag-editor suggestion dropdown is teleported to <body>, so it sits
  // outside tagEditorRef; a click on one of its options must not be read as
  // "outside" and close the editor.
  if ((target as Element)?.closest?.(".tag-editor-menu")) return;
  tagEditorId.value = null;
  tagInput.value = "";
}
watch(tagEditorId, (id) => {
  if (id) document.addEventListener("mousedown", onTagEditorOutside);
  else document.removeEventListener("mousedown", onTagEditorOutside);
});

// Load archived when the archived view is first opened.
watch(showArchived, (sa) => {
  if (sa && archivedConversations.value.length === 0) {
    void loadArchivedConversations();
  }
});

async function fetchSearchResults(query: string, seq: number) {
  searchController?.abort();
  const controller = new AbortController();
  searchController = controller;
  try {
    const results = await api.searchConversationsFTS(query, controller.signal);
    if (!controller.signal.aborted && seq === searchSeq) ftsResults.value = results;
  } catch (error) {
    if (controller.signal.aborted || seq !== searchSeq) return;
    ftsResults.value = [];
    searchError.value = error instanceof Error ? error.message : String(error);
  } finally {
    if (searchController === controller) searchController = null;
    if (seq === searchSeq) searching.value = false;
  }
}

// Debounced FTS search across active + archived conversations. Only the free
// text goes to the server; `tag:` terms are applied client-side.
watch([searchOpen, chaptersEnabled], () => void loadSearchChapters());

watch(searchText, () => {
  ftsResults.value = null;
  searchError.value = null;
  searchController?.abort();
  if (searchTimeout) {
    clearTimeout(searchTimeout);
    searchTimeout = null;
  }
  const seq = ++searchSeq;
  const query = searchText.value.trim();
  if (!query) {
    ftsResults.value = null;
    searching.value = false;
    return;
  }
  searching.value = true;
  searchTimeout = setTimeout(() => void fetchSearchResults(query, seq), SEARCH_DEBOUNCE_MS);
});

const searchAnnouncement = computed(() => {
  const query = searchQuery.value.trim();
  if (!query) return "";
  if (searching.value) return `Searching conversations for ${query}.`;
  const count = searchResults.value?.length ?? 0;
  const byChapter =
    searchResults.value?.filter((c) => chapterScores.value.has(c.conversation_id)).length ?? 0;
  const chapterNote = byChapter ? ` ${byChapter} by chapter title.` : "";
  return `${count} ${count === 1 ? "hit" : "hits"} for ${query}.${chapterNote} Select a result to open it.`;
});

async function refreshSearchResults() {
  const query = searchText.value.trim();
  if (!query) return;
  if (searchTimeout) {
    clearTimeout(searchTimeout);
    searchTimeout = null;
  }
  ftsResults.value = null;
  searchError.value = null;
  searching.value = true;
  await fetchSearchResults(query, ++searchSeq);
}

// Switch back to active conversations when triggered externally.
watch(
  () => props.showActiveTrigger,
  (trigger) => {
    if (trigger && trigger > 0) showArchived.value = false;
  },
);

watch(
  () => props.messageSentTrigger,
  () => {
    if (groupBy.value === "daily") selectDay(shiftLocalDay(new Date(), 0));
  },
);

// Bucket subagents under their parent.
const subagentsByParent = computed<Record<string, ConversationWithState[]>>(() => {
  perfCount("drawer.subagentsByParent");
  resetOrderRefsForResort();
  void resortKey.value;
  const out: Record<string, ConversationWithState[]> = {};
  for (const conv of props.conversations) {
    if (conv.parent_conversation_id) {
      (out[conv.parent_conversation_id] ||= []).push(conv);
    }
  }
  const nextOrder: Record<string, string[]> = {};
  for (const key of Object.keys(out)) {
    const sorted = sortConversationsByBucket(out[key]);
    const { items, order } = applyStableOrder(sorted, subagentOrder[key] || []);
    out[key] = items;
    nextOrder[key] = order;
  }
  subagentOrder = nextOrder;
  return out;
});

// Track which ids exist so newly-added rows animate in.
watch(
  [() => props.conversations, archivedConversations],
  () => {
    const ids = new Set<string>();
    for (const c of props.conversations) ids.add(c.conversation_id);
    for (const c of archivedConversations.value) ids.add(c.conversation_id);
    const prev = seenIds.value;
    if (prev && prev.size === ids.size) {
      let same = true;
      for (const id of ids) {
        if (!prev.has(id)) {
          same = false;
          break;
        }
      }
      if (same) return;
    }
    seenIds.value = ids;
  },
  { immediate: true },
);

// Auto-expand the parent when viewing one of its subagents.
watch(
  [() => props.viewedConversation, showArchived],
  () => {
    const parentId = props.viewedConversation?.parent_conversation_id;
    if (!showArchived.value && parentId && !expandedSubagents.value.has(parentId)) {
      expandedSubagents.value = new Set([...expandedSubagents.value, parentId]);
    }
  },
  { immediate: true },
);

function toggleSubagents(e: MouseEvent, conversationId: string) {
  e.stopPropagation();
  const next = new Set(expandedSubagents.value);
  if (next.has(conversationId)) next.delete(conversationId);
  else next.add(conversationId);
  expandedSubagents.value = next;
}

async function markConversationUnread(id: string) {
  try {
    rowError.value = "";
    await props.markUnread(id);
  } catch (err) {
    rowError.value = errorMessage(err);
  }
}

async function loadArchivedConversations() {
  loadingArchived.value = true;
  try {
    rowError.value = "";
    archivedConversations.value = await api.getArchivedConversations();
  } catch (err) {
    rowError.value = errorMessage(err);
  } finally {
    loadingArchived.value = false;
  }
}

const formatCwdForDisplay = tildifyPath;

// --- Archive / unarchive / delete ---
async function handleArchive(e: MouseEvent, conversationId: string) {
  e.stopPropagation();
  const nextConversation = neighborAfterRemoval(flatVisualOrder, conversationId);
  try {
    rowError.value = "";
    await api.archiveConversation(conversationId);
    emit("removed", conversationId, nextConversation);
    if (showArchived.value) void loadArchivedConversations();
  } catch (err) {
    rowError.value = errorMessage(err);
  }
}
async function handleUnarchive(e: MouseEvent, conversationId: string) {
  e.stopPropagation();
  try {
    rowError.value = "";
    const conversation = await api.unarchiveConversation(conversationId);
    archivedConversations.value = archivedConversations.value.filter(
      (c) => c.conversation_id !== conversationId,
    );
    emit("unarchived", conversation);
  } catch (err) {
    rowError.value = errorMessage(err);
  }
}
function handleDeleteClick(e: MouseEvent, conversationId: string) {
  e.stopPropagation();
  pendingDeleteId.value = conversationId;
}
async function handleConfirmDelete(e: MouseEvent, conversationId: string) {
  e.stopPropagation();
  pendingDeleteId.value = null;
  const nextConversation = neighborAfterRemoval(flatVisualOrder, conversationId);
  const draft =
    conversationId === COMPOSER_ROW_ID ||
    !!props.conversations.find((c) => c.conversation_id === conversationId)?.is_draft;
  // Before the delete: the list stream can drop the row before it returns.
  const landing = rowBeside(conversationId);
  try {
    rowError.value = "";
    // The composer's placeholder has nothing saved to delete.
    if (conversationId !== COMPOSER_ROW_ID) await api.deleteConversation(conversationId);
    archivedConversations.value = archivedConversations.value.filter(
      (c) => c.conversation_id !== conversationId,
    );
    emit("removed", conversationId, nextConversation);
    announceA11y(draft ? "Draft deleted." : "Conversation deleted.");
    // The confirm button went with the row; land on the row below it (else
    // above), which opens if the deleted one was open, or on the composer.
    await nextTick();
    const row = landing && drawerRef.value?.querySelector<HTMLElement>(rowSelector(landing));
    if (row) row.focus();
    else focusMessageInputIfUnfocused();
  } catch (err) {
    rowError.value = errorMessage(err);
    // The confirm button is gone; keep focus on the row that is still there.
    await nextTick();
    drawerRef.value?.querySelector<HTMLElement>(rowSelector(conversationId))?.focus();
  }
}
function rowSelector(id: string): string {
  return `.conversation-item[data-conversation-id="${CSS.escape(id)}"]`;
}
// The id of the row shown below the given one, else above it.
function rowBeside(id: string): string | null {
  const rows = Array.from(
    // Top-level rows only: subagent rows carry no conversation id.
    drawerRef.value?.querySelectorAll<HTMLElement>(".conversation-item[data-conversation-id]") ??
      [],
  );
  const i = rows.findIndex((row) => row.dataset.conversationId === id);
  if (i < 0) return null;
  return (rows[i + 1] ?? rows[i - 1])?.dataset.conversationId ?? null;
}
function handleCancelDelete(e: MouseEvent) {
  e.stopPropagation();
  pendingDeleteId.value = null;
}

function sanitizeSlug(input: string): string {
  return input
    .toLowerCase()
    .replace(/[\s_]+/g, "-")
    .replace(/[^a-z0-9-]+/g, "")
    .replace(/-+/g, "-")
    .replace(/^-|-$/g, "")
    .slice(0, 60)
    .replace(/-$/g, "");
}

async function refreshConversationSnapshots(updated: Conversation) {
  const refreshes: Promise<void>[] = [];
  if (searchText.value.trim()) refreshes.push(refreshSearchResults());
  if (
    showArchived.value ||
    archivedConversations.value.some((c) => c.conversation_id === updated.conversation_id)
  ) {
    refreshes.push(loadArchivedConversations());
  }
  await Promise.all(refreshes);
}

// --- Tags ---
function handleOpenTagEditor(e: MouseEvent, conversationId: string) {
  e.stopPropagation();
  tagEditorId.value = tagEditorId.value === conversationId ? null : conversationId;
  tagInput.value = "";
  setTimeout(() => tagInputRef.value?.focus(), 0);
}
async function saveTags(conversationId: string, tags: string[]) {
  const normalized: string[] = [];
  const seen = new Set<string>();
  for (const tag of tags) {
    const trimmed = tag.trim();
    if (!trimmed || seen.has(trimmed)) continue;
    seen.add(trimmed);
    normalized.push(trimmed);
  }
  try {
    rowError.value = "";
    const updated = await api.updateConversationTags(conversationId, normalized);
    emit("renamed", updated);
    await refreshConversationSnapshots(updated);
  } catch (err) {
    rowError.value = errorMessage(err);
  }
}
async function handleAddTag(conversation: Conversation, tag?: string) {
  const value = (tag ?? tagInput.value).trim().replace(/^#+/, "");
  if (!value) return;
  const current = parseTags(conversation);
  if (current.includes(value)) {
    tagInput.value = "";
    return;
  }
  tagInput.value = "";
  await saveTags(conversation.conversation_id, [...current, value]);
}
// The row tag editor's dropdown: existing tags matching what's typed anywhere
// in their text, ranked best-first, minus the conversation's own tags. A
// typed leading `#` is not part of any stored tag, so it's stripped before
// matching.
function matchTagOffers(conversation: Conversation, typed: string): OfferedTag[] {
  const hashes = /^#+/.exec(typed)?.[0] ?? "";
  return matchTags(
    [...props.conversations, ...archivedConversations.value],
    typed.slice(hashes.length),
    parseTags(conversation),
  );
}
async function handleRemoveTag(conversation: Conversation, tag: string) {
  const current = parseTags(conversation);
  await saveTags(
    conversation.conversation_id,
    current.filter((tg) => tg !== tag),
  );
}

// --- Row actions ---
function conversationActions(conversation: Conversation): MenuItem[] {
  const id = conversation.conversation_id;
  // Search results lack the unread overlay, so ask the list.
  const markUnread: MenuItem[] = unreadConversationIds.value.has(id)
    ? []
    : [
        {
          label: t("markUnread"),
          icon: "pi pi-envelope",
          command: () => void markConversationUnread(id),
        },
      ];
  return [
    {
      label: t("archive"),
      icon: "pi pi-inbox",
      command: ({ originalEvent }) => void handleArchive(originalEvent as MouseEvent, id),
    },
    {
      label: t("rename"),
      icon: "pi pi-pencil",
      command: ({ originalEvent }) => handleStartRename(originalEvent as MouseEvent, conversation),
    },
    {
      label: t("editTags"),
      icon: "pi pi-tag",
      command: ({ originalEvent }) => handleOpenTagEditor(originalEvent as MouseEvent, id),
    },
    ...markUnread,
  ];
}
const unreadConversationIds = computed(
  () => new Set(props.conversations.filter((c) => c.unread).map((c) => c.conversation_id)),
);
// One right-click menu serves every row; opening it on another row moves it.
const contextMenuRef = ref<InstanceType<typeof ContextMenu> | null>(null);
const contextMenuId = ref<string | null>(null);
// Kept after hiding so the items don't vanish while the menu fades out.
const contextMenuItems = shallowRef<MenuItem[]>([]);
// The row the menu was opened on. show() moves focus into the menu, and
// PrimeVue's ContextMenu never gives it back (Escape and Tab only hide it), so
// VoiceOver (VO+Shift+M) and Shift+F10 users would land on <body>.
let contextMenuRow: HTMLElement | null = null;
function openContextMenu(e: MouseEvent, conversation: Conversation) {
  // PrimeVue closes it only on a click. A right-click elsewhere should too;
  // one on a row never gets here, as show() stops its propagation.
  document.addEventListener("contextmenu", hideContextMenu);
  contextMenuItems.value = conversationActions(conversation);
  contextMenuId.value = conversation.conversation_id;
  contextMenuRow = e.currentTarget instanceof HTMLElement ? e.currentTarget : null;
  contextMenuRef.value?.show(e);
}
function hideContextMenu() {
  if (contextMenuId.value !== null) contextMenuRef.value?.hide();
}
function onContextMenuHide() {
  const id = contextMenuId.value;
  const row = contextMenuRow;
  contextMenuId.value = null;
  contextMenuRow = null;
  document.removeEventListener("contextmenu", hideContextMenu);
  // Rename and Edit tags run before the menu hides and focus their own field.
  if (id !== null && (editingId.value === id || tagEditorId.value === id)) return;
  const active = document.activeElement;
  const focusLost =
    active === null ||
    active === document.body ||
    active.closest('[data-testid="conversation-context-menu"]') !== null;
  if (focusLost && row?.isConnected) row.focus();
}

// --- Rename ---
function handleStartRename(e: MouseEvent, conversation: Conversation) {
  e.stopPropagation();
  editingId.value = conversation.conversation_id;
  editingSlug.value = conversation.slug || "";
  setTimeout(() => renameInputRef.value?.select(), 0);
}
async function handleRename(conversationId: string) {
  if (editingId.value !== conversationId) return;
  const sanitized = sanitizeSlug(editingSlug.value);
  if (!sanitized) {
    editingId.value = null;
    return;
  }
  const isDuplicate = [...props.conversations, ...archivedConversations.value].some(
    (c) => c.slug === sanitized && c.conversation_id !== conversationId,
  );
  if (isDuplicate) {
    rowError.value = t("duplicateName");
    return;
  }
  editingId.value = null;
  try {
    rowError.value = "";
    const updated = await api.renameConversation(conversationId, sanitized);
    emit("renamed", updated);
    await refreshConversationSnapshots(updated);
  } catch (err) {
    rowError.value = errorMessage(err);
  }
}
function handleRenameKeyDown(e: KeyboardEvent, conversationId: string) {
  if (isImeComposing(e)) return;
  if (e.key === "Enter") {
    e.preventDefault();
    void handleRename(conversationId);
  } else if (e.key === "Escape") {
    e.preventDefault();
    editingId.value = null;
  }
}

function handleCopyGitHash(e: MouseEvent, hash: string, convId: string) {
  e.stopPropagation();
  navigator.clipboard
    .writeText(hash)
    .then(() => {
      copiedConvId.value = convId;
      if (copyTimeout) clearTimeout(copyTimeout);
      copyTimeout = setTimeout(() => (copiedConvId.value = null), 1500);
    })
    .catch(() => {});
}

function handleGroupByChange(value: GroupBy) {
  const ended = cancelSelection();
  groupBy.value = value;
  selectDay(value === "daily" ? shiftLocalDay(new Date(), 0) : null);
  localStorage.setItem("shelley-group-by", value);
  collapsedGroups.value = new Set();
  announceA11y(withSelectionEnded(ended, `Conversations grouped by ${groupByLabel(value)}.`));
}
// The button goes with the day bar; give focus to the grouping menu's button.
async function turnOffDaily() {
  handleGroupByChange("none");
  await nextTick();
  if (!focusLost()) return;
  (groupMenuRef.value?.querySelector<HTMLElement>("button") ?? searchToggleRef.value?.$el)?.focus();
}
function resortConversations() {
  resortKey.value += 1;
  groupMenuOpen.value = false;
  announceA11y("Conversations sorted by latest activity.");
}
function groupByLabel(value: GroupBy): string {
  const labels: Record<GroupBy, string> = {
    none: t("noGrouping"),
    daily: "Daily",
    cwd: t("directory"),
    git_repo: t("gitRepo"),
    tag: t("tags"),
    participants: t("participants"),
  };
  return labels[value];
}
function toggleGroup(groupKey: string) {
  const next = new Set(collapsedGroups.value);
  if (next.has(groupKey)) next.delete(groupKey);
  else next.add(groupKey);
  collapsedGroups.value = next;
}

function toggleSearch() {
  if (bulkBusy.value) return;
  if (searchOpen.value) {
    closeSearch();
  } else {
    searchOpen.value = true;
    void nextTick(() => queryEditorRef.value?.focusEnd());
  }
}

// Closing search drops every filter with it, so a closed box never leaves the
// list silently filtered.
function closeSearch() {
  queryEditorRef.value?.finishStructuredEdit();
  const ended = setActivity(null);
  searchQuery.value = "";
  searchOpen.value = false;
  if (ended) announceA11y("Selection cancelled.");
}

function clearSearchText() {
  const edit = activeStructuredEdit.value;
  queryEditorRef.value?.finishStructuredEdit();
  searchQuery.value = clearConversationQueryText(searchQuery.value, edit);
  void nextTick(() => queryEditorRef.value?.focusEnd());
}

function clearSearch() {
  queryEditorRef.value?.finishStructuredEdit();
  const ended = setActivity(null);
  searchQuery.value = "";
  if (ended) announceA11y("Selection cancelled.");
  void nextTick(() => queryEditorRef.value?.focusEnd());
}

function toggleUnreadFilter() {
  queryEditorRef.value?.finishStructuredEdit();
  const ended = cancelSelection();
  searchQuery.value = toggleUnreadInQuery(searchQuery.value);
  announceA11y(
    withSelectionEnded(
      ended,
      parsedQuery.value.unreadOnly
        ? "Showing unread or working conversations."
        : "Unread filter off.",
    ),
  );
}
// The button goes with the empty state; land on the list it brings back.
async function clearUnreadFromEmptyState() {
  toggleUnreadFilter();
  await nextTick();
  if (!focusLost()) return;
  (firstVisibleRow() ?? activityTriggerRef.value)?.focus();
}

function startTagFilter() {
  filterMenuDismissed.value = false;
  searchQuery.value = startFilterTermInQuery(searchQuery.value, "tag:");
  void nextTick(() => queryEditorRef.value?.focusEnd());
}

function startUserFilter() {
  filterMenuDismissed.value = false;
  searchQuery.value = startFilterTermInQuery(searchQuery.value, "user:");
  void nextTick(() => queryEditorRef.value?.focusEnd());
}

function onSearchKeyDown(e: KeyboardEvent) {
  if (isImeComposing(e)) return;
  const offers = tagMenuOpen.value
    ? visibleOfferedTags.value
    : userMenuOpen.value
      ? visibleOfferedUsers.value
      : [];
  // While a filter dropdown is up it owns the arrows and Enter.
  if (filterMenuOpen.value && offers.length > 0) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      highlightIndex.value = (highlightIndex.value + 1) % offers.length;
      return;
    }
    if (e.key === "ArrowUp") {
      e.preventDefault();
      highlightIndex.value = (highlightIndex.value - 1 + offers.length) % offers.length;
      return;
    }
    const activeEditRaw = activeStructuredEdit.value
      ? searchQuery.value.slice(activeStructuredEdit.value.start, activeStructuredEdit.value.end)
      : "";
    const quotedTag =
      tagMenuOpen.value &&
      (/^tag:"/i.test(activeEditRaw) || /(?:^|\s)tag:"[^"]*$/i.test(searchQuery.value));
    const spaceCompletes =
      e.key === " " &&
      !quotedTag &&
      (userMenuOpen.value
        ? (activeUserPrefix.value?.trim().length ?? 0) > 0
        : (activeTagPrefix.value?.trim().length ?? 0) > 0);
    if (e.key === "Enter" || e.key === "Tab" || spaceCompletes) {
      e.preventDefault();
      const pick = offers[highlightIndex.value];
      if (pick) {
        if (userMenuOpen.value) chooseUser(pick.term);
        else chooseTerm(pick.term);
      }
      return;
    }
  }
  if (e.key === "Escape") {
    e.preventDefault();
    if (selectionMode.value) {
      cancelSelectionAndSay();
      return;
    }
    // Escape peels one layer at a time: dropdown, visible input, then box.
    if (filterMenuOpen.value) {
      filterMenuDismissed.value = true;
    } else if (
      searchText.value ||
      activeTagPrefix.value !== null ||
      activeUserPrefix.value !== null
    ) {
      clearSearchText();
    } else {
      closeSearch();
      // Escape removed the field under focus; return to the search toggle.
      void nextTick(() => searchToggleRef.value?.$el?.focus());
    }
  }
}

function onNewConversationClick(e: MouseEvent) {
  if (handleModifiedNavClick(e, "/new")) return;
  emit("new-conversation");
}

// --- Derived lists ---
const workingIds = computed(() => workingConversationIds(props.conversations));

function filterUnread<T extends Conversation>(conversations: T[]): T[] {
  return parsedQuery.value.unreadOnly
    ? conversations.filter(
        (c) =>
          unreadConversationIds.value.has(c.conversation_id) ||
          workingIds.value.has(c.conversation_id),
      )
    : conversations;
}

function filterDrawerQuery<T extends Conversation>(conversations: T[], query: ParsedQuery): T[] {
  const matches = filterUnread(filterConversationsByQuery(conversations, query));
  const activity = activityFilter.value;
  if (!activity) return matches;
  const cutoff = Date.now() - activity.days * 86_400_000;
  return matches.filter((c) =>
    activity.mode === "active"
      ? Date.parse(c.updated_at) > cutoff
      : Date.parse(c.updated_at) <= cutoff,
  );
}
const stableTopLevelConversations = computed(() => {
  perfCount("drawer.topLevel");
  resetOrderRefsForResort();
  void resortKey.value;
  const sorted = sortConversationsByBucket(
    props.conversations.filter((c) => !c.parent_conversation_id),
  );
  const { items, order } = applyStableOrder(sorted, topOrder);
  topOrder = order;
  return items;
});
const topLevelConversations = computed(() =>
  filterDrawerQuery(
    filterConversationsByParticipantQuery(
      filterConversationsByDay(stableTopLevelConversations.value, selectedDay.value),
      selectedUsers.value,
      parsedQuery.value.includeUnattributed,
    ),
    parsedQuery.value,
  ),
);

const draftLabels = computed<Record<string, string>>(() => {
  const drafts = props.conversations.filter((c) => c.is_draft);
  const pinned = draftLabelsPinned;
  const used = new Set<number>();
  for (const d of drafts) {
    const n = pinned[d.conversation_id];
    if (n !== undefined) used.add(n);
  }
  const unpinned = drafts
    .filter((d) => pinned[d.conversation_id] === undefined)
    .sort((a, b) => (a.created_at < b.created_at ? -1 : 1));
  let next = 1;
  for (const d of unpinned) {
    while (used.has(next)) next++;
    pinned[d.conversation_id] = next;
    used.add(next);
  }
  const live = new Set(drafts.map((d) => d.conversation_id));
  for (const id of Object.keys(pinned)) {
    if (!live.has(id)) delete pinned[id];
  }
  const labels: Record<string, string> = {};
  for (const d of drafts) {
    const n = pinned[d.conversation_id];
    labels[d.conversation_id] = n === 1 ? "draft" : `draft ${n}`;
  }
  return labels;
});

const stableArchivedConversations = computed(() => {
  resetOrderRefsForResort();
  void resortKey.value;
  const sorted = sortConversationsByBucket(archivedConversations.value);
  const { items, order } = applyStableOrder(sorted, archivedOrder);
  archivedOrder = order;
  return filterDrawerQuery(
    filterConversationsByParticipantQuery(
      filterConversationsByDay(items, selectedDay.value),
      selectedUsers.value,
      parsedQuery.value.includeUnattributed,
    ),
    parsedQuery.value,
  );
});

// "Searching" means the FTS query is non-empty. A query of only `tag:` terms
// is a filter over the normal list, not a search — so the list keeps its
// grouping and ordering instead of collapsing into flat search results.
const isSearching = computed(() => searchText.value.trim().length > 0);

const calendarDayCounts = computed(() => {
  const pool = isSearching.value
    ? (searchResults.value ?? [])
    : showArchived.value
      ? archivedConversations.value
      : props.conversations.filter(
          (c) => !c.parent_conversation_id && c.conversation_id !== COMPOSER_ROW_ID,
        );
  const matches = filterDrawerQuery(
    filterConversationsByParticipantQuery(
      pool,
      selectedUsers.value,
      parsedQuery.value.includeUnattributed,
    ),
    parsedQuery.value,
  );
  const counts = new Map<string, number>();
  for (const conversation of matches) {
    const key = new Date(conversation.updated_at).toDateString();
    counts.set(key, (counts.get(key) ?? 0) + 1);
  }
  return counts;
});

function calendarDayCount(date: { year: number; month: number; day: number }): number {
  return calendarDayCounts.value.get(new Date(date.year, date.month, date.day).toDateString()) ?? 0;
}

// Keep the rows behind an open tag picker stable. Removing a selected tag can
// broaden a tiny result set into hundreds of conversations; mounting those
// rows while the picker is still open makes the chip click visibly stall.
// The picker options still recompute immediately, while the conversation list
// applies the broader filter once the picker closes or a replacement is chosen.
const tagMenuConversationSnapshot = shallowRef<(Conversation | ConversationWithState)[] | null>(
  null,
);
watch(
  () => parsedQuery.value.unreadOnly,
  () => (tagMenuConversationSnapshot.value = null),
);
const displayedConversations = computed<(Conversation | ConversationWithState)[]>(() => {
  if (filterMenuOpen.value && tagMenuConversationSnapshot.value) {
    return tagMenuConversationSnapshot.value;
  }
  // Search results apply the same predicate stack as active and archived
  // rows. Those lists establish stable order before filtering.
  if (isSearching.value)
    return filterDrawerQuery(
      filterConversationsByParticipantQuery(
        filterConversationsByDay(searchResults.value ?? [], selectedDay.value),
        selectedUsers.value,
        parsedQuery.value.includeUnattributed,
      ),
      parsedQuery.value,
    );
  return showArchived.value ? stableArchivedConversations.value : topLevelConversations.value;
});
// What counts and day labels say: the composer's row stands in for a chat
// the server has yet to create, so it isn't counted.
const shownChatCount = computed(
  () => displayedConversations.value.filter((c) => c.conversation_id !== COMPOSER_ROW_ID).length,
);
const displayedConversationIds = computed(
  () => new Set(displayedConversations.value.map((conversation) => conversation.conversation_id)),
);
// Drafts have no archive or tags to change, so selection skips them, and the
// composer's row until the server names its conversation.
const selectableConversations = computed(() =>
  displayedConversations.value.filter((c) => !c.is_draft && c.conversation_id !== COMPOSER_ROW_ID),
);
const selectableIds = computed(
  () => new Set(selectableConversations.value.map((c) => c.conversation_id)),
);
const selectedConversations = computed(() =>
  selectableConversations.value.filter((c) => selectionIds.value.has(c.conversation_id)),
);
const allSelected = computed(
  () =>
    selectableConversations.value.length > 0 &&
    selectedConversations.value.length === selectableConversations.value.length,
);
watch([searchQuery, showArchived], cancelSelectionOnListChange);
async function runBulk(action: () => Promise<void>): Promise<boolean> {
  if (bulkBusy.value) return false;
  bulkBusy.value = true;
  rowError.value = "";
  bulkStatus.value = "";
  bulkUndo.value = null;
  try {
    await action();
    return true;
  } catch (error) {
    // One alert: what was done, the way back, then the error.
    const done = bulkStatus.value;
    const undo = bulkUndo.value ? "; Undo is available" : "";
    rowError.value = done ? `${done}${undo}. ${errorMessage(error)}` : errorMessage(error);
    return false;
  } finally {
    bulkBusy.value = false;
  }
}
// Progress shows on screen for each step; the screen reader hears the result.
function sayBulkResult(text: string) {
  bulkStatus.value = text;
  announceA11y(bulkUndo.value ? `${text}. Undo is available.` : `${text}.`);
}
async function undoBulk() {
  const undo = bulkUndo.value;
  if (!undo) return;
  // The Undo button unmounts while it runs; keep focus in the drawer.
  const hadFocus = !!undoButtonRef.value?.$el?.contains(document.activeElement);
  const done = await runBulk(async () => {
    try {
      await undo();
    } catch (error) {
      bulkUndo.value = undo;
      throw error;
    }
  });
  if (done) sayBulkResult("Undone");
  await nextTick();
  if (!hadFocus || !focusLost()) return;
  if (done) (firstVisibleRow() ?? selectButtonRef.value?.$el)?.focus();
  else undoButtonRef.value?.$el?.focus();
}
function setBulkUndo(actions: (() => Promise<void>)[], refresh: () => Promise<void>) {
  const total = actions.length;
  bulkUndo.value = async () => {
    const progress = () => (bulkStatus.value = `${total - actions.length} of ${total} undone`);
    progress();
    try {
      while (actions.length) {
        await actions[0]!();
        actions.shift();
        progress();
      }
    } finally {
      await refresh();
    }
  };
}
async function applyBulkTags(changes: Record<string, boolean>): Promise<boolean> {
  const targets = [...selectedConversations.value];
  return runBulk(async () => {
    let updated: Conversation | null = null;
    let completed = 0;
    try {
      for (const conversation of targets) {
        const tags = new Set(parseTags(conversation));
        for (const [tag, enabled] of Object.entries(changes)) {
          if (enabled) tags.add(tag);
          else tags.delete(tag);
        }
        updated = await api.updateConversationTags(conversation.conversation_id, [...tags]);
        emit("renamed", updated);
        bulkStatus.value = `Tags updated on ${++completed} of ${targets.length} conversations`;
      }
    } finally {
      if (updated) await refreshConversationSnapshots(updated);
    }
    sayBulkResult(`Tags updated on ${targets.length} conversations`);
  });
}
async function archiveSelection() {
  const restore = showArchived.value;
  const targets = selectedConversations.value.filter((c) => (restore ? c.archived : !c.archived));
  const done: string[] = [];
  const refresh = async () => {
    if (showArchived.value) await loadArchivedConversations();
    if (searchText.value.trim()) await refreshSearchResults();
  };
  const next = flatVisualOrder.find((c) => !selectionIds.value.has(c.conversation_id)) ?? null;
  // Focus goes to the row after the selection, else the one before it.
  let lastSelected = -1;
  flatVisualOrder.forEach((c, index) => {
    if (selectionIds.value.has(c.conversation_id)) lastSelected = index;
  });
  const neighbours = [
    ...flatVisualOrder.slice(lastSelected + 1),
    ...flatVisualOrder.slice(0, lastSelected).reverse(),
  ]
    .filter((c) => !selectionIds.value.has(c.conversation_id))
    .map((c) => c.conversation_id);
  const success = await runBulk(async () => {
    try {
      for (const conversation of targets) {
        const id = conversation.conversation_id;
        if (restore) {
          const updated = await api.unarchiveConversation(id);
          archivedConversations.value = [];
          emit("unarchived", updated);
        } else {
          await api.archiveConversation(id);
          archivedConversations.value = [];
          emit("removed", id, next);
        }
        done.push(id);
        bulkStatus.value = `${done.length} of ${targets.length} ${restore ? "restored" : "archived"}`;
      }
    } finally {
      if (!restore && done.length) {
        setBulkUndo(
          done.map((id) => async () => {
            const updated = await api.unarchiveConversation(id);
            archivedConversations.value = [];
            emit("unarchived", updated);
          }),
          refresh,
        );
      }
      if (done.length) await refresh();
    }
    sayBulkResult(`${done.length} ${restore ? "restored" : "archived"}`);
  });
  if (!success) return;
  cancelSelection();
  // The bulk bar under focus is gone: land on the row after the selection,
  // or on Undo when nothing is left in the list.
  await nextTick();
  const row = neighbours
    .map((id) =>
      drawerRef.value?.querySelector<HTMLElement>(
        `.conversation-list .conversation-item[data-conversation-id="${id}"]`,
      ),
    )
    .find((el) => el && el.getClientRects().length > 0);
  (row ?? undoButtonRef.value?.$el ?? selectButtonRef.value?.$el)?.focus();
}
const cacheActiveTopLevelRows = computed(
  () =>
    !showArchived.value &&
    !isSearching.value &&
    (groupBy.value === "none" || groupBy.value === "daily"),
);

// The list the tag dropdown describes: whichever list is on screen,
// participant-scoped but unfiltered by tags, so counts match the visible
// participant scope.
const tagFilterPool = computed<ConversationWithParticipants[]>(() => {
  if (isSearching.value)
    return filterConversationsByParticipantQuery(
      filterConversationsByDay(filterUnread(searchResults.value ?? []), selectedDay.value),
      selectedUsers.value,
      parsedQuery.value.includeUnattributed,
    );
  const pool = showArchived.value
    ? archivedConversations.value
    : props.conversations.filter((c) => !c.parent_conversation_id);
  return filterConversationsByParticipantQuery(
    filterConversationsByDay(filterUnread(pool), selectedDay.value),
    selectedUsers.value,
    parsedQuery.value.includeUnattributed,
  );
});

// The same on-screen source before participant scoping: the rows the
// participant facet actually decides on (drafts and subagents pass through
// it unconditionally). Identifies when that filter, rather than a text/tag
// miss, caused an empty state, and sizes the user picker's offers.
const participantFilterPool = computed<ConversationWithParticipants[]>(() => {
  const pool = isSearching.value
    ? (searchResults.value ?? [])
    : showArchived.value
      ? archivedConversations.value
      : props.conversations.filter((c) => !c.parent_conversation_id && !c.is_draft);
  return filterConversationsByDay(pool, selectedDay.value);
});

// A dropdown entry. Each carries the whole token it inserts, so the untagged
// entry — `is:untagged`, not a tag — is not a special case in the keyboard
// and click paths.
interface TagOffer {
  tag: string;
  count: number;
  // The token written into the query when this entry is chosen.
  term: string;
  // Rendered without a leading `#`, since it is not a tag.
  untagged?: boolean;
}
const currentOfferedTags = computed<TagOffer[]>(() => {
  const offers: TagOffer[] = offeredTags(tagFilterPool.value, selectedTags.value).map((o) => ({
    tag: o.tag,
    count: o.count,
    term: formatTagTerm(o.tag),
  }));
  // "Untagged" only appears before any tag is chosen: nothing both carries
  // a tag and has none.
  if (selectedTags.value.length === 0 && !parsedQuery.value.untaggedOnly) {
    const count = tagFilterPool.value.filter((c) => parseTags(c).length === 0).length;
    if (count > 0) {
      offers.push({ tag: t("untagged"), count, term: UNTAGGED_TERM, untagged: true });
    }
  }
  return offers;
});
const visibleOfferedTags = computed(() => {
  const typed = activeTagPrefix.value ?? "";
  return rankExactMatchFirst(
    currentOfferedTags.value.filter((o) => tagMatchesQuery(o.tag, typed)),
    (o) => (o.untagged ? "" : o.tag),
    typed,
  );
});

interface UserOffer {
  email: string;
  count: number;
  term: string;
}
const currentOfferedUsers = computed<UserOffer[]>(() => {
  const selected = new Set(selectedUsers.value.map((email) => email.trim().toLowerCase()));
  const candidates = new Map<string, string>();
  const pool = filterDrawerQuery(participantFilterPool.value, parsedQuery.value);
  for (const conversation of pool) {
    for (const participant of conversation.participants ?? []) {
      const email = participant.email.trim();
      const folded = email.toLowerCase();
      if (!folded || selected.has(folded) || candidates.has(folded)) continue;
      candidates.set(folded, email);
    }
  }
  const offers: UserOffer[] = [];
  for (const email of candidates.values()) {
    const count = filterConversationsByParticipantQuery(
      pool,
      [...selectedUsers.value, email],
      false,
    ).length;
    if (count > 0) offers.push({ email, count, term: formatUserTerm(email) });
  }
  return offers.sort((a, b) => b.count - a.count || a.email.localeCompare(b.email));
});
const visibleOfferedUsers = computed(() => {
  const typed = activeUserPrefix.value ?? "";
  const needle = typed.trim().toLowerCase();
  return rankExactMatchFirst(
    currentOfferedUsers.value.filter((offer) => offer.email.toLowerCase().includes(needle)),
    (offer) => offer.email,
    typed,
  );
});
const addUserFilterTooltip = computed(() => ({
  value: "All users added",
  disabled: currentOfferedUsers.value.length > 0,
}));

// A dropdown is open whenever the caret sits in a `tag:` or `user:` term.
// Dismissing it latches until the active term changes.
const filterMenuDismissed = ref(false);
const tagMenuOpen = computed(
  () => searchOpen.value && activeTagPrefix.value !== null && !filterMenuDismissed.value,
);
const userMenuOpen = computed(
  () => searchOpen.value && activeUserPrefix.value !== null && !filterMenuDismissed.value,
);
const filterMenuOpen = computed(() => tagMenuOpen.value || userMenuOpen.value);
watch([activeTagPrefix, activeUserPrefix], () => {
  filterMenuDismissed.value = false;
  highlightIndex.value = 0;
});
function onTagMenuOutside(e: MouseEvent) {
  if (searchWrapRef.value && !searchWrapRef.value.contains(e.target as Node)) {
    filterMenuDismissed.value = true;
  }
}
watch(filterMenuOpen, (open) => {
  if (open) {
    tagMenuConversationSnapshot.value = [...displayedConversations.value];
    document.addEventListener("mousedown", onTagMenuOutside);
  } else {
    tagMenuConversationSnapshot.value = null;
    document.removeEventListener("mousedown", onTagMenuOutside);
  }
});

// True only when the tag filter is what emptied the list, i.e. removing it
// would bring rows back — otherwise a search matching nothing would be
// blamed on the filter.
const emptiedByTagFilter = computed(
  () =>
    queryHasTagFilter(parsedQuery.value) &&
    displayedConversations.value.length === 0 &&
    tagFilterPool.value.length > 0,
);
const emptiedByParticipantFilter = computed(
  () =>
    (selectedUsers.value.length > 0 || parsedQuery.value.includeUnattributed) &&
    displayedConversations.value.length === 0 &&
    filterDrawerQuery(participantFilterPool.value, parsedQuery.value).length > 0,
);

// Keep the keyboard highlight in range as the offered set narrows.
watch(visibleOfferedTags, () => {
  if (highlightIndex.value >= visibleOfferedTags.value.length) highlightIndex.value = 0;
});
watch(visibleOfferedUsers, () => {
  if (highlightIndex.value >= visibleOfferedUsers.value.length) highlightIndex.value = 0;
});

// Completing a middle edit rewrites its exact range. A trailing partial keeps
// the existing behavior of adding a space for the next term.
function chooseTerm(term: string) {
  if (queryEditorRef.value?.completeStructuredTerm(term)) {
    highlightIndex.value = 0;
    return;
  }
  searchQuery.value = completeTermInQuery(searchQuery.value, term);
  highlightIndex.value = 0;
  void nextTick(() => queryEditorRef.value?.focusEnd());
}

function chooseUser(term: string) {
  if (queryEditorRef.value?.completeStructuredTerm(term)) {
    const withoutUnattributed = removeUnattributedFromQuery(searchQuery.value);
    const removedUnattributed = withoutUnattributed !== searchQuery.value;
    searchQuery.value = withoutUnattributed;
    highlightIndex.value = 0;
    if (removedUnattributed) void nextTick(() => queryEditorRef.value?.focusEnd());
    return;
  }
  searchQuery.value = completeTermInQuery(removeUnattributedFromQuery(searchQuery.value), term);
  highlightIndex.value = 0;
  void nextTick(() => queryEditorRef.value?.focusEnd());
}

// Row chips and the filter share one path: both edit the query.
function toggleTagFilter(tag: string) {
  searchQuery.value = toggleTagInQuery(searchQuery.value, tag);
  if (!searchOpen.value) searchOpen.value = true;
}

// Drops the tag terms but keeps the free text, so clearing a filter does not
// also throw away what the user was searching for.
function clearTagFilter() {
  let next = searchQuery.value;
  for (const tag of selectedTags.value) next = removeTagFromQuery(next, tag);
  next = removeUntaggedFromQuery(next);
  searchQuery.value = next.trim() === "" ? "" : next;
}

function clearParticipantFilter() {
  let next = searchQuery.value;
  for (const user of selectedUsers.value) next = removeUserFromQuery(next, user);
  next = removeUnattributedFromQuery(next);
  searchQuery.value = next.trim() === "" ? "" : next;
}

interface Group {
  label: string;
  conversations: ConversationWithState[];
}
const groupedConversations = computed<[string, Group][] | null>(() => {
  if (
    groupBy.value === "none" ||
    groupBy.value === "daily" ||
    showArchived.value ||
    isSearching.value
  )
    return null;
  resetOrderRefsForResort();
  void resortKey.value;

  const groups = new Map<string, Group>();
  const ungrouped: ConversationWithState[] = [];
  for (const conv of topLevelConversations.value) {
    let key: string | null = null;
    if (groupBy.value === "cwd") {
      key = conv.cwd || null;
    } else if (groupBy.value === "git_repo") {
      key = conv.git_worktree_root || conv.git_repo_root || null;
    } else if (groupBy.value === "tag") {
      // The key is the whole sorted tag set, so every conversation appears
      // exactly once (a tag-per-group layout would duplicate rows).
      key = tagGroupKey(conv);
    } else if (groupBy.value === "participants") {
      key = participantGroupKey(conv);
    }
    if (!key) {
      ungrouped.push(conv);
      continue;
    }
    let group = groups.get(key);
    if (!group) {
      const label =
        groupBy.value === "tag"
          ? tagGroupLabel(conv)
          : groupBy.value === "participants"
            ? participantGroupLabel(key)
            : formatCwdForDisplay(key) || key;
      group = { label, conversations: [] };
      groups.set(key, group);
    }
    group.conversations.push(conv);
  }

  // Rows within a group keep their own stable order (new arrivals on top,
  // reset by "re-sort"), independent of where they fall in the global list.
  const nextGroupOrder: Record<string, string[]> = {};
  const stableGroupRows = (key: string, rows: ConversationWithState[]) => {
    const { items, order } = applyStableOrder(
      sortConversationsByBucket(rows),
      groupOrder[key] || [],
    );
    nextGroupOrder[key] = order;
    return items;
  };
  for (const [key, group] of groups)
    group.conversations = stableGroupRows(key, group.conversations);

  // Tag and participant groups sort alphabetically by their tuple, so a
  // group's position is predictable from its name (participant groups the
  // current user belongs to come first). The recency-ordered modes route
  // through applyStableKeyOrder instead; that pass is skipped here because it
  // pins seen keys to old positions, stranding a new group at the top of an
  // alphabetical list.
  let sorted: [string, Group][];
  if (groupBy.value === "tag") {
    sorted = [...groups.entries()].sort(([a], [b]) => compareTagGroupKeys(a, b));
    groupKeysOrder = sorted.map(([k]) => k);
  } else if (groupBy.value === "participants") {
    sorted = [...groups.entries()].sort(([a], [b]) =>
      compareParticipantGroupKeys(a, b, currentUserEmail),
    );
    groupKeysOrder = sorted.map(([k]) => k);
  } else {
    const allGroups = new Map<string, ConversationWithState[]>();
    for (const conv of stableTopLevelConversations.value) {
      const key =
        groupBy.value === "cwd"
          ? conv.cwd || null
          : conv.git_worktree_root || conv.git_repo_root || null;
      if (!key) continue;
      let group = allGroups.get(key);
      if (!group) {
        group = [];
        allGroups.set(key, group);
      }
      group.push(conv);
    }
    const desiredKeys = [...allGroups.entries()]
      .sort((a, b) => maxBucket(b[1]) - maxBucket(a[1]))
      .map(([k]) => k);
    const stableKeys = applyStableKeyOrder(desiredKeys, groupKeysOrder);
    groupKeysOrder = stableKeys;
    sorted = stableKeys.filter((k) => groups.has(k)).map((k) => [k, groups.get(k)!]);
  }

  if (ungrouped.length > 0) {
    const ungroupedLabel =
      groupBy.value === "tag"
        ? t("untagged")
        : groupBy.value === "participants"
          ? t("unattributed")
          : t("other");
    sorted.push([
      "__ungrouped__",
      { label: ungroupedLabel, conversations: stableGroupRows("__ungrouped__", ungrouped) },
    ]);
  }
  groupOrder = nextGroupOrder;
  return sorted;
});

// The hover title for a truncated group heading: the full label for tag
// groups (their key is NUL-joined, not for eyes), the untruncated path else.
function groupTitle(key: string, group: Group): string | undefined {
  if (key === "__ungrouped__") return undefined;
  return groupBy.value === "tag" || groupBy.value === "participants" ? group.label : key;
}

// Maintain the flat visual order for archive-based next-selection.
watch(
  [groupedConversations, displayedConversations, collapsedGroups],
  ([grouped, displayed, collapsed]) => {
    flatVisualOrder = grouped
      ? grouped.flatMap(([key, group]) => (collapsed.has(key) ? [] : group.conversations))
      : displayed;
  },
  { immediate: true },
);

onUnmounted(() => {
  window.removeEventListener("shelley-chapters-updated", onChaptersUpdated);
  stopEnhancement();
  searchController?.abort();
  if (searchTimeout) clearTimeout(searchTimeout);
  if (copyTimeout) clearTimeout(copyTimeout);
  document.removeEventListener("mousedown", onGroupMenuOutside);
  document.removeEventListener("mousedown", onTagMenuOutside);
  document.removeEventListener("mousedown", onPendingDeleteOutside);
  document.removeEventListener("mousedown", onTagEditorOutside);
  document.removeEventListener("contextmenu", hideContextMenu);
});

// Share all row-relevant state + handlers with ConversationDrawerRow via inject.
watch(collapsedGroups, cancelSelectionOnListChange);
watch(selectableIds, (ids) => {
  if (!bulkBusy.value)
    selectionIds.value = new Set([...selectionIds.value].filter((id) => ids.has(id)));
});
provide(DrawerCtxKey, {
  t,
  selectionMode,
  selectionIds,
  selectableIds,
  bulkBusy,
  toggleSelection,
  currentConversationId: computed(() => props.currentConversationId),
  searchText,
  searchOpen,
  chapterIndex,
  chapterScores,
  showParticipantBadges: multipleParticipantsAvailable,
  terminalCounts: computed(() => {
    const counts: Record<string, number> = {};
    for (const tm of props.ephemeralTerminals) {
      if (tm.conversationId !== null) {
        counts[tm.conversationId] = (counts[tm.conversationId] ?? 0) + 1;
      }
    }
    return counts;
  }),
  subagentsByParent,
  workingIds,
  expandedSubagents,
  seenIds,
  copiedConvId,
  pendingDeleteId,
  pendingDeleteRef,
  editingId,
  editingSlug,
  renameInputRef,
  tagEditorId,
  tagInput,
  tagEditorRef,
  tagInputRef,
  draftLabels,
  groupBy,
  selectedTags,
  selectedUsers,
  toggleTagFilter,
  formatCwdForDisplay,
  handleModifiedClick,
  handleAuxClick,
  selectConversation: (c: Conversation) => {
    emit("select-conversation", c);
    focusMessageInputAfterSelection();
  },
  toggleSubagents,
  handleStartRename,
  conversationActions,
  openContextMenu,
  contextMenuId,
  handleRename,
  handleRenameKeyDown,
  handleAddTag,
  matchTagOffers,
  handleRemoveTag,
  handleUnarchive,
  handleCopyGitHash,
  handleDeleteClick,
  handleConfirmDelete,
  handleCancelDelete,
});
</script>

<style scoped>
button.drawer-search-shelley {
  border: 1px solid var(--border);
  border-radius: 6px;
  padding: 5px 10px;
  background: var(--bg-secondary);
  color: var(--text-primary);
  font-weight: 500;
}
button.drawer-search-shelley:hover:not(:disabled) {
  border-color: var(--link-color);
  background: var(--bg-base);
}
button.drawer-search-shelley:disabled {
  opacity: 0.5;
}
</style>
