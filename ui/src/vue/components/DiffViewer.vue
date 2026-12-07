<!-- Vue port of components/DiffViewer.tsx. Monaco diff modal with a file tree
     (DiffFileTree.vue), commit/range selection (CommitPicker.vue +
     RangeToggle.vue), comments, and edit/auto-save. PRESERVES EXACTLY the selectors the
     diff-viewer-find.spec.ts e2e depends on: .diff-viewer-overlay,
     .diff-viewer-editor, select.diff-viewer-select, .monaco-editor,
     .find-widget.visible, the "Find" textbox, and the Ctrl+F-opens-find /
     Escape-closes-find-not-viewer behavior, plus all diff-viewer-* /
     diff-tree-* class, role, aria-label, and visible-text contracts.

     Emits (React callback props):
       close             -> onClose
       comment-text-change -> onCommentTextChange(text)
       cwd-change        -> onCwdChange(cwd) -->
<template>
  <div v-if="isOpen" class="diff-viewer-overlay">
    <div
      ref="containerRef"
      class="diff-viewer-container"
      role="dialog"
      aria-modal="true"
      aria-label="Diff viewer"
      tabindex="-1"
      @keydown="onDialogKeydown"
    >
      <!-- Toast notifications -->
      <div
        v-if="saveStatus !== 'idle'"
        :class="`diff-viewer-toast diff-viewer-toast-${saveStatus}`"
        :role="saveStatus === 'error' ? 'alert' : 'status'"
        :aria-live="saveStatus === 'error' ? 'assertive' : 'polite'"
      >
        <template v-if="saveStatus === 'saving'">💾 Saving...</template>
        <template v-else-if="saveStatus === 'saved'">✅ Saved</template>
        <template v-else-if="saveStatus === 'error'">❌ Error saving</template>
      </div>
      <div
        v-if="amendStatus !== 'idle'"
        :class="`diff-viewer-toast diff-viewer-toast-${amendStatus}`"
        :role="amendStatus === 'error' ? 'alert' : 'status'"
        :aria-live="amendStatus === 'error' ? 'assertive' : 'polite'"
      >
        <template v-if="amendStatus === 'saving'">💾 Amending...</template>
        <template v-else-if="amendStatus === 'saved'">✅ Amended</template>
        <template v-else-if="amendStatus === 'error'">❌ Error amending</template>
      </div>
      <div
        v-if="review.sent.value && !review.error.value"
        class="diff-viewer-toast diff-viewer-toast-saved"
        role="status"
        data-testid="review-recording-sent"
      >
        ✅ Sent — transcribing in the conversation
      </div>
      <div v-if="showKeyboardHint" class="diff-viewer-toast diff-viewer-toast-hint">
        ⌨️ Use . , for next/prev change, &lt; &gt; for files
      </div>

      <!-- Mobile header -->
      <div
        v-if="isMobile"
        class="diff-viewer-header diff-viewer-header-mobile"
        data-review="Toolbar"
      >
        <div class="diff-viewer-header-main">
          <div class="diff-viewer-mobile-selectors" :inert="recordingLocked">
            <CommitPicker
              :diffs="diffs"
              :selected-diff="selectedDiff"
              :selected-to="selectedTo"
              :is-mobile="isMobile"
              @change="onCommitChange"
              @open="loadCommitStats"
            />
            <div v-if="diffView === 'files'" class="diff-viewer-file-selector-wrapper">
              <select
                :value="selectedFile || ''"
                class="diff-viewer-select"
                aria-label="Commit messages and changed files"
                :disabled="files.length === 0"
                @change="selectedFile = ($event.target as HTMLSelectElement).value || null"
              >
                <option value="">{{ files.length === 0 ? "No files" : "Choose file..." }}</option>
                <option v-for="file in files" :key="file.path" :value="file.path">
                  {{ fileOptionLabel(file) }}
                </option>
              </select>
              <span v-if="fileIndexIndicator" class="diff-viewer-file-index">{{
                fileIndexIndicator
              }}</span>
            </div>
          </div>
          <ReviewRecordingStatus
            v-if="recordingLocked"
            :phase="review.phase.value"
            :levels="review.levels"
            :current="review.current"
          />
        </div>
        <ReviewRecordButton
          v-if="canRecord || review.phase.value !== 'idle'"
          :phase="review.phase.value"
          :starts-conversation="startsConversation"
          :elapsed-ms="review.elapsedMs"
          @start="review.start"
          @stop="review.stop"
          @cancel="review.cancel"
        />
        <button
          type="button"
          class="diff-viewer-mode-btn"
          :class="{ active: readingMode === 'text' }"
          :aria-pressed="readingMode === 'text'"
          @click="toggleReadingMode"
        >
          {{ readingMode === "text" ? "Visual diff" : "Text diff" }}
        </button>
        <button
          v-if="canOpenSelectedFile"
          type="button"
          class="diff-viewer-mode-btn"
          @click="openSelectedFile"
        >
          Open file
        </button>
        <button
          v-tooltip.top="dirTooltip"
          class="diff-viewer-dir-btn"
          :aria-label="`Git directory: ${cwd}. Click to change`"
          :aria-disabled="recordingLocked"
          @click="openDirPicker"
        >
          <span v-html="DIR_ICON" />
        </button>
        <button
          v-tooltip.top="closeTooltip"
          class="diff-viewer-close"
          :aria-label="closeTooltip"
          :aria-disabled="recordingLocked"
          @click="requestClose"
        >
          ×
        </button>
      </div>

      <!-- Desktop header -->
      <div v-else class="diff-viewer-header" data-review="Toolbar">
        <div class="diff-viewer-header-row">
          <button
            v-if="layout === 'sidebar'"
            v-tooltip.top="'Hide sidebar'"
            type="button"
            class="btn-icon diff-viewer-collapse-btn"
            aria-label="Hide sidebar"
            @click="setLayout('header')"
          >
            <svg fill="none" stroke="currentColor" viewBox="0 0 24 24" width="20" height="20">
              <path
                stroke-linecap="round"
                stroke-linejoin="round"
                :stroke-width="2"
                d="M13 5l7 7-7 7M5 5l7 7-7 7"
              />
            </svg>
          </button>
          <button
            v-else
            v-tooltip.top="'Show sidebar'"
            type="button"
            class="btn-icon diff-viewer-expand-btn"
            aria-label="Show sidebar"
            @click="setLayout('sidebar')"
          >
            <svg fill="none" stroke="currentColor" viewBox="0 0 24 24" width="20" height="20">
              <path
                stroke-linecap="round"
                stroke-linejoin="round"
                :stroke-width="2"
                d="M11 19l-7-7 7-7m8 14l-7-7 7-7"
              />
            </svg>
          </button>

          <div class="diff-viewer-header-main">
            <div
              v-if="layout === 'header'"
              class="diff-viewer-selectors-row"
              :inert="recordingLocked"
            >
              <div class="diff-viewer-selector-group">
                <label class="diff-viewer-selector-label">Commits</label>
                <CommitPicker
                  :diffs="diffs"
                  :selected-diff="selectedDiff"
                  :selected-to="selectedTo"
                  :is-mobile="isMobile"
                  @change="onCommitChange"
                  @open="loadCommitStats"
                />
              </div>
              <div v-if="diffView === 'files'" class="diff-viewer-selector-group">
                <label :for="fileSelectId" class="diff-viewer-selector-label"
                  >Commit messages and changed files</label
                >
                <div class="diff-viewer-file-selector-wrapper">
                  <select
                    :id="fileSelectId"
                    :value="selectedFile || ''"
                    class="diff-viewer-select"
                    :disabled="files.length === 0"
                    @change="selectedFile = ($event.target as HTMLSelectElement).value || null"
                  >
                    <option value="">
                      {{ files.length === 0 ? "No files" : "Choose file..." }}
                    </option>
                    <option v-for="file in files" :key="file.path" :value="file.path">
                      {{ fileOptionLabel(file) }}
                    </option>
                  </select>
                  <span v-if="fileIndexIndicator" class="diff-viewer-file-index">{{
                    fileIndexIndicator
                  }}</span>
                </div>
              </div>
            </div>
            <div
              v-else
              class="diff-viewer-header-title"
              :title="currentTitleTooltip ?? undefined"
              :inert="recordingLocked"
            >
              {{ currentTitleText ?? "\u00a0" }}
            </div>
            <ReviewRecordingStatus
              v-if="recordingLocked"
              :phase="review.phase.value"
              :levels="review.levels"
              :current="review.current"
            />
          </div>

          <div class="diff-viewer-controls-row">
            <template v-if="diffView === 'files'">
              <div class="diff-viewer-nav-buttons">
                <button
                  v-tooltip.top="'Previous file (<)'"
                  class="diff-viewer-nav-btn"
                  v-aria-disabled="!hasPrevFile"
                  aria-label="Previous file (<)"
                  @click="goToPreviousFile"
                >
                  <span v-html="PREV_FILE_ICON" />
                </button>
                <button
                  v-tooltip.top="'Previous change (,)'"
                  class="diff-viewer-nav-btn"
                  :disabled="!fileDiff || editorBlocked"
                  aria-label="Previous change (,)"
                  @click="goToPreviousChange"
                >
                  <span v-html="PREV_CHANGE_ICON" />
                </button>
                <button
                  v-tooltip.top="'Next change (.)'"
                  class="diff-viewer-nav-btn"
                  :disabled="!fileDiff || editorBlocked"
                  aria-label="Next change (.)"
                  @click="goToNextChange"
                >
                  <span v-html="NEXT_CHANGE_ICON" />
                </button>
                <button
                  v-tooltip.top="'Next file (>)'"
                  class="diff-viewer-nav-btn"
                  v-aria-disabled="!hasNextFile"
                  aria-label="Next file (>)"
                  @click="goToNextFile()"
                >
                  <span v-html="NEXT_FILE_ICON" />
                </button>
              </div>
              <div class="diff-viewer-mode-toggle">
                <button
                  v-tooltip.top="
                    readingMode === 'text' ? 'Show visual diff' : 'Show linear text diff'
                  "
                  :class="`diff-viewer-mode-btn ${readingMode === 'text' ? 'active' : ''}`"
                  :aria-pressed="readingMode === 'text'"
                  @click="toggleReadingMode"
                >
                  {{ readingMode === "text" ? "Visual" : "Text" }}
                </button>
                <button
                  v-tooltip.top="'Comment mode'"
                  :class="`diff-viewer-mode-btn ${mode === 'comment' ? 'active' : ''}`"
                  aria-label="Comment mode"
                  :aria-pressed="mode === 'comment'"
                  @click="mode = 'comment'"
                >
                  💬
                </button>
                <button
                  v-tooltip.top="'Edit mode'"
                  :class="`diff-viewer-mode-btn ${mode === 'edit' ? 'active' : ''}`"
                  aria-label="Edit mode"
                  :aria-pressed="mode === 'edit'"
                  @click="mode = 'edit'"
                >
                  ✏️
                </button>
              </div>
              <button
                v-if="canOpenSelectedFile"
                v-tooltip.top="'Open current file in workspace editor'"
                type="button"
                class="diff-viewer-mode-btn"
                @click="openSelectedFile"
              >
                Open file
              </button>
            </template>
            <ReviewRecordButton
              v-if="canRecord || review.phase.value !== 'idle'"
              :phase="review.phase.value"
              :starts-conversation="startsConversation"
              :elapsed-ms="review.elapsedMs"
              @start="review.start"
              @stop="review.stop"
              @cancel="review.cancel"
            />
            <button
              v-tooltip.top="dirTooltip"
              class="diff-viewer-dir-btn"
              :aria-label="`Git directory: ${cwd}. Click to change`"
              :aria-disabled="recordingLocked"
              @click="openDirPicker"
            >
              <span v-html="DIR_ICON" />
            </button>
            <button
              v-tooltip.top="closeTooltip"
              class="diff-viewer-close"
              :aria-label="closeTooltip"
              :aria-disabled="recordingLocked"
              @click="requestClose"
            >
              ×
            </button>
          </div>
        </div>
      </div>

      <ReviewRecordingBar
        :busy="recordingLocked"
        :error="review.error.value"
        :pending="review.pending.value"
        :conversation-id="recordingConversationId"
        @retry="review.retry"
        @download="review.download"
        @discard="review.discard"
        @dismiss="review.dismissError"
      />

      <div
        v-if="tourAvailable"
        class="diff-viewer-view-switcher"
        role="group"
        aria-label="Diff view"
      >
        <button
          type="button"
          :class="['diff-viewer-view-btn', { active: diffView === 'tour' }]"
          :aria-pressed="diffView === 'tour'"
          @click="diffView = 'tour'"
        >
          Tour
        </button>
        <button
          type="button"
          :class="['diff-viewer-view-btn', { active: diffView === 'files' }]"
          :aria-pressed="diffView === 'files'"
          @click="diffView = 'files'"
        >
          Files
        </button>
      </div>
      <!-- Once built, the tour appears in place of this (see CommitTourAction). -->
      <div v-else-if="isOpen && tourCommit" class="diff-viewer-view-switcher">
        <CommitTourAction
          :cwd="cwd"
          :hash="tourCommit.id"
          :conversation-id="tourConversationId ?? null"
          :navigate="openTourWorker"
          @present="markTour"
        />
      </div>

      <!-- Error banner -->
      <div v-if="error && diffView === 'files'" class="diff-viewer-error" role="alert">
        {{ error }}
      </div>
      <div
        v-else-if="highlightsError && diffView === 'files'"
        class="diff-viewer-error"
        role="alert"
      >
        {{ highlightsError }}
      </div>

      <!-- Main content -->
      <div
        :class="`diff-viewer-content${!isMobile && layout === 'sidebar' ? ' diff-viewer-content-sidebar' : ''}`"
      >
        <aside v-if="!isMobile && layout === 'sidebar'" class="diff-viewer-sidebar">
          <div
            class="diff-viewer-sidebar-section diff-viewer-sidebar-commits"
            data-review="Commits"
          >
            <div class="diff-viewer-sidebar-label"><span>Commits</span></div>
            <div class="diff-viewer-sidebar-range">
              <RangeToggle
                :selected-diff="selectedDiff"
                :selected-to="selectedTo"
                @change="onCommitChange"
              />
            </div>
            <div class="diff-viewer-sidebar-commits-scroll">
              <div v-if="sidebarCommits.length === 0" class="diff-viewer-file-list-empty">
                No commits
              </div>
              <ul
                v-else
                ref="commitListRef"
                class="diff-viewer-commit-list"
                role="listbox"
                aria-label="Commits"
                @keydown="onCommitListKeydown"
              >
                <li v-for="(d, idx) in sidebarCommits" :key="d.id" role="none">
                  <button
                    type="button"
                    :class="commitItemClass(d, idx)"
                    :title="
                      d.id === 'working'
                        ? workingChangesStatus(d).description
                        : `${d.message}\n${d.id}`
                    "
                    role="option"
                    :aria-selected="selectedDiff === d.id"
                    :tabindex="commitOptionTabIndex(idx)"
                    :data-commit-index="idx"
                    @focus="focusedCommitIdx = idx"
                    @click="onCommitListClick(d)"
                  >
                    <div class="diff-viewer-commit-list-line1">
                      <span class="diff-viewer-commit-list-subject">{{
                        d.id === "working" ? "Working Changes" : d.message
                      }}</span>
                      <span
                        v-if="d.id === 'working'"
                        :class="['working-changes-status', d.filesCount === 0 ? 'clean' : 'dirty']"
                        >{{ workingChangesStatus(d).label }}</span
                      >
                      <span v-if="d.hasTour" class="commit-picker-tour-badge">tour</span>
                      <span v-if="d.hasHighlights" class="commit-picker-highlights-badge"
                        >highlights</span
                      >
                    </div>
                    <div
                      v-if="d.id !== 'working' && ((d.refs ?? []).length > 0 || d.isMergeBase)"
                      class="diff-viewer-commit-list-refs"
                    >
                      <span v-for="ref in d.refs ?? []" :key="ref" :class="commitRefClass(ref)">{{
                        ref
                      }}</span>
                      <span
                        v-if="d.isMergeBase && !(d.refs ?? []).some((r) => r.includes('/'))"
                        class="diff-viewer-commit-list-ref mergebase"
                        title="Merge-base with @{upstream}"
                        >merge-base</span
                      >
                    </div>
                  </button>
                </li>
              </ul>
            </div>
          </div>
          <div
            class="diff-viewer-sidebar-section diff-viewer-sidebar-files"
            :data-review="diffView === 'tour' ? 'Tour contents' : 'Changed files'"
          >
            <template v-if="diffView === 'tour'">
              <div class="diff-viewer-sidebar-label"><span>Table of Contents</span></div>
              <div ref="tourContentsScrollRef" class="diff-viewer-sidebar-tour-scroll">
                <div v-if="tourLoading" class="diff-viewer-file-list-empty">Loading tour...</div>
                <div v-else-if="tourError" class="diff-viewer-file-list-empty">
                  Tour unavailable
                </div>
                <CommitTourContents
                  v-else-if="tourContents.length > 0"
                  :items="tourContents"
                  :active-anchor="activeTourAnchor"
                  :expanded-anchors="expandedTourAnchors"
                  @select="scrollToTourAnchor"
                  @expand-change="setTourExpanded"
                />
                <div v-else class="diff-viewer-file-list-empty">No tour sections</div>
              </div>
            </template>
            <template v-else>
              <div class="diff-viewer-sidebar-label">
                <span>{{
                  highlights
                    ? "Commit Messages and Files by Importance"
                    : "Commit Messages and Files"
                }}</span>
                <span v-if="fileIndexIndicator" class="diff-viewer-file-index">{{
                  fileIndexIndicator
                }}</span>
              </div>
              <div class="diff-viewer-sidebar-files-scroll">
                <div class="diff-viewer-file-list" aria-label="Files">
                  <div v-if="files.length === 0" class="diff-viewer-file-list-empty">No files</div>
                  <div v-else class="diff-viewer-file-tree-wrap">
                    <DiffFileTree
                      :entries="treeEntries"
                      :selected-real-path="selectedFile"
                      :ordered="!!highlights"
                      @select="selectSidebarFile"
                    />
                  </div>
                </div>
              </div>
            </template>
          </div>
        </aside>
        <div ref="mainRef" class="diff-viewer-main" tabindex="-1">
          <div v-if="diffView === 'tour'" class="diff-viewer-tour-pane">
            <div v-if="tourLoading" class="diff-viewer-loading">
              <div class="spinner"></div>
              <span>Loading tour...</span>
            </div>
            <div v-else-if="tourError" class="diff-viewer-tour-error">{{ tourError }}</div>
            <CommitTourView
              v-else-if="tourResponse"
              ref="tourViewRef"
              :tour="tourResponse"
              :commit-message="selectedTourCommitMessage"
              :expanded-anchors="expandedTourAnchors"
              :cwd="cwd"
              @expand-change="setTourExpanded"
              @active-anchor-change="handleTourActiveAnchor"
              @open-comment="openTourComment"
            />
          </div>
          <div v-show="diffView === 'files'" class="diff-viewer-files-pane" data-review="Files">
            <div v-if="loading && !fileDiff" class="diff-viewer-loading">
              <div class="spinner"></div>
              <span>Loading...</span>
            </div>
            <div
              v-if="readingMode === 'visual' && !loading && !monacoLoaded && !fileDiff && !error"
              class="diff-viewer-loading"
            >
              <div class="spinner"></div>
              <span>Loading editor...</span>
            </div>
            <div
              v-if="!loading && !fileDiff && !error && (readingMode === 'text' || monacoLoaded)"
              class="diff-viewer-empty"
            >
              <p>Select a diff and file to view changes.</p>
              <p v-if="readingMode === 'visual'" class="diff-viewer-hint">
                Click a line to comment, or select text and click Comment.
              </p>
            </div>
            <section
              v-if="fileDiff?.tooLarge"
              ref="largePanelRef"
              class="diff-viewer-empty diff-viewer-large"
              data-testid="large-file-panel"
              tabindex="-1"
              :aria-label="`Too large to display: ${fileDiff.path}`"
            >
              <h2>Too large to display</h2>
              <p>{{ selectedFile }}</p>
              <p>{{ fileDiff.limitReason }} This file has not been loaded.</p>
              <p>
                Before: {{ fileDiff.oldExists ? formatFileSize(fileDiff.oldBytes) : "none" }} ·
                After: {{ fileDiff.newExists ? formatFileSize(fileDiff.newBytes) : "none" }}
              </p>
              <p>
                <a
                  :href="binaryDownloadURL('patch')"
                  :aria-label="`Download patch: ${fileDiff.path}`"
                  download
                  >Download patch</a
                >
              </p>
              <p class="diff-viewer-hint">Choose another file to continue reviewing.</p>
            </section>
            <!-- A binary file: one toggle between the panel and its bytes as text.
                 One button whose name changes, so focus stays on it. -->
            <div v-if="fileDiff?.binary && !fileDiff.tooLarge" class="diff-viewer-binary-toolbar">
              <button
                type="button"
                class="btn-secondary"
                :aria-disabled="loading ? 'true' : undefined"
                @click="toggleBinaryText"
              >
                {{ showBinaryAsText ? "Binary view" : "View as text" }}
              </button>
            </div>
            <!-- Text mode is the only pane in the a11y tree when active. Monaco must
                 not stay mounted with display:none — VO still finds its blank
                 editor block (and Copy grabs nothing). -->
            <section
              v-if="fileDiff && !editorBlocked && (readingMode === 'text' || !monacoLoaded)"
              ref="textDiffRef"
              class="diff-viewer-text"
              tabindex="-1"
              :aria-label="linearDiffLabel"
            >
              <h2>{{ fileDiff.path }}</h2>
              <p>{{ linearDiffSummary }}</p>
              <ol class="diff-viewer-text-lines" aria-label="Changed lines">
                <li
                  v-for="line in linearDiffLines"
                  :key="line.key"
                  :class="`diff-viewer-text-line diff-viewer-text-line-${line.kind}`"
                  :aria-label="line.ariaLabel"
                  :tabindex="line.change === undefined ? undefined : -1"
                  :data-change="line.change"
                >
                  <span class="diff-viewer-text-number" aria-hidden="true">{{ line.number }}</span>
                  <span class="diff-viewer-text-kind" aria-hidden="true">{{ line.marker }}</span>
                  <code>{{ line.text || " " }}</code>
                  <span v-if="line.highlight" class="diff-viewer-text-highlight" aria-hidden="true"
                    >★ {{ line.highlight }}</span
                  >
                </li>
              </ol>
            </section>
            <section
              v-if="binaryPanel && fileDiff"
              ref="binaryPanelRef"
              class="diff-viewer-binary"
              data-testid="binary-file-panel"
              tabindex="-1"
              :aria-label="`Binary file ${fileDiff.path}`"
            >
              <div class="diff-viewer-binary-sides">
                <div
                  class="diff-viewer-binary-side"
                  :class="{ 'diff-viewer-binary-side-empty': !fileDiff.oldExists }"
                  :style="{ flex: binaryBeforeRatio }"
                >
                  <div v-if="fileDiff.oldExists" class="diff-viewer-binary-side-content">
                    <div v-if="fileDiff.oldImage" class="diff-viewer-binary-image">
                      <img :src="binaryMediaURL('before')" :alt="`Before: ${selectedFile}`" />
                    </div>
                    <div v-else-if="fileDiff.oldAudio" class="diff-viewer-binary-audio">
                      <audio
                        :src="binaryMediaURL('before')"
                        :aria-label="`Before: ${selectedFile}`"
                        controls
                        preload="metadata"
                      />
                    </div>
                    <template v-else>
                      <div class="diff-viewer-binary-line">Before: binary file</div>
                      <a
                        class="diff-viewer-binary-download"
                        :href="binaryDownloadURL('before')"
                        :aria-label="`Download before: ${selectedFile}`"
                        download
                        >Download</a
                      >
                    </template>
                  </div>
                  <span v-else class="sr-only">No file before this change.</span>
                </div>
                <div
                  class="diff-viewer-binary-side"
                  :class="{ 'diff-viewer-binary-side-empty': !fileDiff.newExists }"
                  :style="{ flex: 1 - binaryBeforeRatio }"
                >
                  <div v-if="fileDiff.newExists" class="diff-viewer-binary-side-content">
                    <div v-if="fileDiff.newImage" class="diff-viewer-binary-image">
                      <img :src="binaryMediaURL('after')" :alt="`After: ${selectedFile}`" />
                    </div>
                    <div v-else-if="fileDiff.newAudio" class="diff-viewer-binary-audio">
                      <audio
                        :src="binaryMediaURL('after')"
                        :aria-label="`After: ${selectedFile}`"
                        controls
                        preload="metadata"
                      />
                    </div>
                    <template v-else>
                      <div class="diff-viewer-binary-line">After: binary file</div>
                      <a
                        class="diff-viewer-binary-download"
                        :href="binaryDownloadURL('after')"
                        :aria-label="`Download after: ${selectedFile}`"
                        download
                        >Download</a
                      >
                    </template>
                  </div>
                  <span v-else class="sr-only">File deleted by this change.</span>
                </div>
              </div>
            </section>
            <div
              v-if="readingMode === 'visual' && monacoLoaded"
              ref="editorContainerRef"
              class="diff-viewer-editor"
              :aria-hidden="!fileDiff || editorBlocked ? 'true' : undefined"
              :style="{ display: editorBlocked ? 'none' : undefined }"
            />
            <!-- Floating "add comment" prompt shown next to a selection in comment mode -->
            <button
              v-if="commentPrompt"
              v-tooltip.top="'Add comment on selection'"
              class="diff-viewer-comment-prompt"
              :style="{ top: `${commentPrompt.top}px`, left: `${commentPrompt.left}px` }"
              @mousedown.prevent
              @click="openCommentFromPrompt"
            >
              💬 Comment
            </button>
          </div>
        </div>
      </div>

      <!-- Mobile floating nav buttons -->
      <div v-if="isMobile && diffView === 'files'" class="diff-viewer-mobile-nav">
        <button
          v-tooltip.top="
            mode === 'comment' ? 'Comment mode (tap to switch)' : 'Edit mode (tap to switch)'
          "
          :class="`diff-viewer-mobile-nav-btn diff-viewer-mobile-mode-btn ${mode === 'comment' ? 'active' : ''}`"
          :aria-label="
            mode === 'comment' ? 'Comment mode (tap to switch)' : 'Edit mode (tap to switch)'
          "
          :aria-pressed="mode === 'comment'"
          @click="mode = mode === 'comment' ? 'edit' : 'comment'"
        >
          {{ mode === "comment" ? "💬" : "✏️" }}
        </button>
        <button
          v-tooltip.top="'Previous file (<)'"
          class="diff-viewer-mobile-nav-btn"
          v-aria-disabled="!hasPrevFile"
          aria-label="Previous file (<)"
          @click="goToPreviousFile"
        >
          <span v-html="PREV_FILE_ICON" />
        </button>
        <button
          v-tooltip.top="'Previous change (,)'"
          class="diff-viewer-mobile-nav-btn"
          :disabled="!fileDiff || editorBlocked"
          aria-label="Previous change (,)"
          @click="goToPreviousChange"
        >
          <span v-html="PREV_CHANGE_ICON" />
        </button>
        <button
          v-tooltip.top="'Next change (.)'"
          class="diff-viewer-mobile-nav-btn"
          :disabled="!fileDiff || editorBlocked"
          aria-label="Next change (.)"
          @click="goToNextChange"
        >
          <span v-html="NEXT_CHANGE_ICON" />
        </button>
        <button
          v-tooltip.top="'Next file (>)'"
          class="diff-viewer-mobile-nav-btn"
          v-aria-disabled="!hasNextFile"
          aria-label="Next file (>)"
          @click="goToNextFile()"
        >
          <span v-html="NEXT_FILE_ICON" />
        </button>
      </div>

      <!-- Comment dialog -->
      <CommentDialog
        v-if="tourCommentTarget"
        :key="`tour-${tourCommentDialogOpens}`"
        v-model:text="tourCommentText"
        :where="tourCommentTarget.where"
        :quoted="tourCommentTarget.selectedText"
        @submit="handleAddTourComment"
        @cancel="tourCommentTarget = null"
      />
      <CommentDialog
        v-else-if="showCommentDialog"
        :key="commentDialogOpens"
        v-model:text="commentText"
        :where="lineCommentLabel(showCommentDialog, true)"
        :quoted="
          showCommentDialog.highlight
            ? `${showCommentDialog.selectedText}\n${highlightQuote(showCommentDialog.highlight)}`
            : showCommentDialog.selectedText
        "
        @submit="handleAddComment"
        @cancel="showCommentDialog = null"
      />
    </div>

    <!-- Directory picker -->
    <DirectoryPickerModal
      :is-open="showDirPicker"
      :initial-path="cwd"
      folders-only
      @close="showDirPicker = false"
      @select="onDirSelect"
    />
  </div>
</template>

<script setup lang="ts">
import { vAriaDisabled } from "../utils/ariaDisabled";
import {
  computed,
  inject,
  nextTick,
  onMounted,
  onUnmounted,
  ref,
  shallowRef,
  useId,
  watch,
} from "vue";
import type * as Monaco from "monaco-editor";
import { api, type GitTourResponse } from "../../services/api";
import { announceA11y } from "../../services/a11yAnnouncer";
import { loadMonaco } from "../../services/monaco";
import {
  followScreenReaderMode,
  monacoAccessibilitySupport,
} from "../composables/monacoScreenReader";
import { useDarkMode } from "../../services/theme";
import {
  isTopModal,
  popModalEscape,
  pushModalEscape,
  trapFocusOnTab,
} from "../composables/modalEscapeStack";
import { buildTourCommentBlock, type TourCommentTarget } from "../composables/tourComments";
import {
  highlightQuote,
  lineCommentLabel,
  truncateWithEllipsis,
  useMonacoComments,
} from "../composables/monacoComments";
import { WorkspaceContextKey } from "../composables/workspaceContext";
import CommentDialog from "./CommentDialog.vue";
import CommitTourView from "./CommitTourView.vue";
import CommitTourContents from "./CommitTourContents.vue";
import CommitPicker from "./CommitPicker.vue";
import RangeToggle from "./RangeToggle.vue";
import DirectoryPickerModal from "./DirectoryPickerModal.vue";
import DiffFileTree from "./DiffFileTree.vue";
import { changeRuns, describeChange, lineChangeRun, linearDiff } from "./linearDiff";
import ReviewRecordButton from "./ReviewRecordButton.vue";
import CommitTourAction from "./CommitTourAction.vue";
import { navigateToConversationSlug } from "../composables/subagentLive";
import ReviewRecordingBar from "./ReviewRecordingBar.vue";
import ReviewRecordingStatus from "./ReviewRecordingStatus.vue";
import {
  clipSelection,
  collapse,
  type ReviewContext,
  type ReviewSide,
  type ReviewTarget,
} from "./reviewCapture";
import {
  reviewRecordingSupported,
  useReviewRecording,
  type ReviewConversationStart,
} from "./useReviewRecording";
import {
  COMMIT_MESSAGES_DIR,
  orderedRealPathOrder,
  treeRealPathOrder,
  type DiffFileTreeEntry,
} from "./diffFileTree";
import { highlightsByFile, orderByHighlights, showHighlights } from "./commitHighlights";
import { buildTourContents } from "./commitTourContents";
import { defaultDiffSelection, workingChangesStatus } from "./diffViewerModel";
import type {
  CommitHighlights,
  GitDiffInfo,
  GitFileInfo,
  GitFileDiff,
  GitCommitMessage,
} from "../../types";

const props = defineProps<{
  cwd: string;
  isOpen: boolean;
  initialCommit?: string;
  // File to select once initialCommit's file list loads (e.g. from the git
  // graph diffstat). Consumed on the first load only.
  initialFile?: string;
  // Conversation that receives narrated review recordings. Without one, each
  // recording starts a conversation (startReviewConversation), shown once the
  // recording is sent (followReviewConversation); with neither, no Record.
  recordingConversationId?: string;
  startReviewConversation?: () => ReviewConversationStart;
  followReviewConversation?: () => (conversationId: string) => void;
  // Conversation that builds tours on request; none hides Build tour.
  tourConversationId?: string;
}>();
const emit = defineEmits<{
  (e: "close"): void;
  (e: "comment-text-change", text: string): void;
  (e: "cwd-change", cwd: string): void;
}>();

type ViewMode = "comment" | "edit";
type ReadingMode = "visual" | "text";
type LinearDiffLine = {
  key: string;
  kind: "context" | "added" | "removed";
  marker: string;
  number: string;
  text: string;
  ariaLabel: string;
  highlight?: string;
  // On a change run's first row: that run's index. The row's label starts
  // with the change, so the change keys speak once, through focus.
  change?: number;
};

const COMMIT_MSG_PREFIX = "commit-message:";
const MOBILE_LINE_DECORATIONS_WIDTH = 8;
const DESKTOP_LINE_DECORATIONS_WIDTH = 10;
const MOBILE_SCROLLBAR_SIZE = 8;
const DESKTOP_VERTICAL_SCROLLBAR_SIZE = 14;
const DESKTOP_HORIZONTAL_SCROLLBAR_SIZE = 10;
const MOBILE_OVERVIEW_RULER_LANES = 1;
const DESKTOP_OVERVIEW_RULER_LANES = 3;
// When one side of the diff is empty (new/deleted file), give the non-empty
// side most of the width. Monaco clamps splitViewDefaultRatio to [0.1, 0.9].
const EMPTY_SIDE_SPLIT_RATIO = 0.1;

function isCommitMessageFile(path: string): boolean {
  return path.startsWith(COMMIT_MSG_PREFIX);
}
function commitHashFromPath(path: string): string {
  return path.slice(COMMIT_MSG_PREFIX.length);
}
function formatCommitMessage(msg: GitCommitMessage): string {
  let text = msg.subject;
  if (msg.body) text += "\n\n" + msg.body;
  return text;
}

// SVG icon markup (rendered via v-html into <span>). Mirrors the React icon
// components: two-chevron file nav + single-chevron change nav + dir folder.
const PREV_FILE_ICON =
  '<svg width="16" height="16" viewBox="0 0 16 16" fill="currentColor"><path d="M8 2L2 8l6 6V2z" /><path d="M14 2L8 8l6 6V2z" /></svg>';
const PREV_CHANGE_ICON =
  '<svg width="16" height="16" viewBox="0 0 16 16" fill="currentColor"><path d="M10 2L4 8l6 6V2z" /></svg>';
const NEXT_CHANGE_ICON =
  '<svg width="16" height="16" viewBox="0 0 16 16" fill="currentColor"><path d="M6 2l6 6-6 6V2z" /></svg>';
const NEXT_FILE_ICON =
  '<svg width="16" height="16" viewBox="0 0 16 16" fill="currentColor"><path d="M2 2l6 6-6 6V2z" /><path d="M8 2l6 6-6 6V2z" /></svg>';
const DIR_ICON =
  '<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M22 19a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h5l2 3h9a2 2 0 0 1 2 2z" /></svg>';

// --- Reactive state (mirrors React useState) ---
const isDark = useDarkMode();
const fileSelectId = useId();
const commitListRef = ref<HTMLUListElement | null>(null);
const focusedCommitIdx = ref(0);
const diffs = ref<GitDiffInfo[]>([]);
const gitRoot = ref<string | null>(null);
const showDirPicker = ref(false);
const selectedDiff = ref<string | null>(null);
const selectedTo = ref<"working" | "self">("working");
const diffView = ref<"tour" | "files">("files");
const tourResponse = ref<GitTourResponse | null>(null);
const tourViewRef = ref<{ scrollToAnchor: (anchor: string) => void } | null>(null);
const tourContentsScrollRef = ref<HTMLElement | null>(null);
const activeTourAnchor = ref<string | null>(null);
const expandedTourAnchors = ref(new Set<string>());
let tourContentsResizeObserver: ResizeObserver | null = null;
const tourLoading = ref(false);
const tourError = ref<string | null>(null);
const files = ref<GitFileInfo[]>([]);
const selectedFile = ref<string | null>(null);
const workspace = inject(WorkspaceContextKey, null);
const canOpenSelectedFile = computed(
  () =>
    !!workspace &&
    !!gitRoot.value &&
    !!selectedFile.value &&
    !isCommitMessageFile(selectedFile.value),
);

function openSelectedFile() {
  if (
    !workspace ||
    !gitRoot.value ||
    !selectedFile.value ||
    isCommitMessageFile(selectedFile.value)
  )
    return;
  workspace.openFile(`${gitRoot.value.replace(/\/+$/, "")}/${selectedFile.value}`);
  emit("close");
}
// Highlights for the selected single commit, if it has any; they order
// `files` and annotate lines in the editor.
const highlights = ref<CommitHighlights | null>(null);
// Files still load, unranked, when highlights fail to.
const highlightsError = ref<string | null>(null);
const highlightsByPath = computed(() => highlightsByFile(highlights.value));
let pendingInitialFile: string | undefined;
let loadDiffsRequestId = 0;
let loadFilesRequestId = 0;
let loadFileDiffRequestId = 0;
const fileDiff = ref<GitFileDiff | null>(null);
const showBinaryAsText = ref(false);
const binaryPanel = computed(
  () => !fileDiff.value?.tooLarge && !!fileDiff.value?.binary && !showBinaryAsText.value,
);
const editorBlocked = computed(() => !!fileDiff.value?.tooLarge || binaryPanel.value);
function formatFileSize(bytes = 0): string {
  if (bytes < 1024) return `${bytes} B`;
  return `${(bytes / 1024).toLocaleString(undefined, { maximumFractionDigits: 1 })} KiB`;
}
const binaryBeforeRatio = computed(() =>
  !fileDiff.value?.oldExists
    ? EMPTY_SIDE_SPLIT_RATIO
    : !fileDiff.value?.newExists
      ? 1 - EMPTY_SIDE_SPLIT_RATIO
      : 0.5,
);
const binaryPanelRef = ref<HTMLElement | null>(null);
const largePanelRef = ref<HTMLElement | null>(null);
// One toolbar button flips between the panel and the bytes as text, so focus
// stays on it; the switch is announced like a file selection.
async function toggleBinaryText() {
  if (loading.value || !selectedDiff.value || !selectedFile.value) return;
  const path = selectedFile.value;
  if (showBinaryAsText.value) showBinaryAsText.value = false;
  else await loadFileDiff(selectedDiff.value, path, true);
  if (selectedFile.value !== path || !fileDiff.value?.binary) return;
  announceA11y(`${path}, ${showBinaryAsText.value ? "binary file as text" : "binary view"}.`);
}
function binaryMediaURL(side: "before" | "after"): string {
  return binaryDownloadURL(side).replace(`&download=${side}`, `&preview=${side}`);
}
function binaryDownloadURL(side: "before" | "after" | "patch"): string {
  if (!selectedDiff.value || !selectedFile.value) return "";
  return (
    api.gitFileDiffURL(
      selectedDiff.value,
      selectedFile.value,
      props.cwd,
      selectedDiff.value === "working" ? undefined : selectedTo.value,
    ) + `&download=${side}`
  );
}
const loading = ref(false);
const error = ref<string | null>(null);
const monacoLoaded = ref(false);
const currentChangeIndex = ref(-1);
const saveStatus = ref<"idle" | "saving" | "saved" | "error">("idle");
const mode = ref<ViewMode>("comment");
// Linear text is the default (VO-friendly). Visual Monaco is opt-in per open.
const readingMode = ref<ReadingMode>("text");
const commitMessages = ref<GitCommitMessage[]>([]);
const selectedTourCommitMessage = computed(() => {
  const hash = tourResponse.value?.hash;
  return hash ? (commitMessages.value.find((message) => message.hash === hash) ?? null) : null;
});
const amendStatus = ref<"idle" | "saving" | "saved" | "error">("idle");
const showKeyboardHint = ref(false);
const isMobile = ref(window.innerWidth < 768);
const tourCommentTarget = ref<TourCommentTarget | null>(null);
const tourCommentText = ref("");
const tourCommentDialogOpens = ref(0);
// Switching between Tour and Files closes any pending tour comment dialog.
watch(diffView, (view) => {
  tourCommentTarget.value = null;
  tourCommentText.value = "";
  if (view === "tour") showKeyboardHint.value = false;
});

const layout = ref<"header" | "sidebar">(
  (() => {
    try {
      const v = localStorage.getItem("diff-viewer-layout");
      return v === "sidebar" ? "sidebar" : "header";
    } catch {
      return "header";
    }
  })(),
);

function toggleReadingMode() {
  readingMode.value = readingMode.value === "text" ? "visual" : "text";
  // The two views number different change lists; the keys start over.
  currentChangeIndex.value = -1;
  announceA11y(`${readingMode.value === "text" ? "Linear text" : "Visual"} diff view.`);
}

const linearDiffLabel = computed(() => {
  const path = fileDiff.value?.path ?? "";
  const oldPath = files.value.find((f) => f.path === path)?.oldPath;
  return `Linear diff for ${path}${oldPath ? `, renamed from ${oldPath}` : ""}`;
});
const linearEdits = computed(() =>
  fileDiff.value ? linearDiff(fileDiff.value.oldContent, fileDiff.value.newContent) : [],
);
const textChangeRuns = computed(() => changeRuns(linearEdits.value));

const linearDiffLines = computed<LinearDiffLine[]>(() => {
  if (!fileDiff.value) return [];
  const runStarts = new Map(textChangeRuns.value.map((run, i) => [run.start, i]));
  const total = textChangeRuns.value.length;
  const fileHighlights = new Map(
    (highlightsByPath.value.get(fileDiff.value.path) ?? []).map((h) => [h.line, h.comment]),
  );
  const rows: LinearDiffLine[] = [];
  let oldNumber = 0;
  let newNumber = 0;
  for (const edit of linearEdits.value) {
    if (edit.kind !== "added") oldNumber++;
    if (edit.kind !== "removed") newNumber++;
    const spokenKind =
      edit.kind === "added" ? "Added" : edit.kind === "removed" ? "Removed" : "Unchanged";
    const number = edit.kind === "added" ? `${newNumber}` : `${oldNumber}`;
    const location =
      edit.kind === "context"
        ? `old line ${oldNumber}, new line ${newNumber}`
        : edit.kind === "removed"
          ? `old line ${oldNumber}`
          : `new line ${newNumber}`;
    const highlight = edit.kind === "removed" ? undefined : fileHighlights.get(newNumber);
    const change = runStarts.get(rows.length);
    const changeLabel =
      change === undefined
        ? ""
        : `${describeChange(textChangeRuns.value[change], change, total)}. `;
    rows.push({
      key: `${edit.kind}:${oldNumber}:${newNumber}:${rows.length}`,
      kind: edit.kind,
      marker: edit.kind === "added" ? "+" : edit.kind === "removed" ? "−" : " ",
      number,
      text: edit.text,
      ariaLabel: `${changeLabel}${spokenKind}, ${location}: ${edit.text || "blank line"}${highlight ? `. Highlight: ${highlight}` : ""}`,
      highlight,
      change,
    });
  }
  return rows;
});

const linearDiffSummary = computed(() => {
  const added = linearDiffLines.value.filter((line) => line.kind === "added").length;
  const removed = linearDiffLines.value.filter((line) => line.kind === "removed").length;
  const highlighted = linearDiffLines.value.filter((line) => line.highlight).length;
  return `${added} ${added === 1 ? "line" : "lines"} added, ${removed} ${removed === 1 ? "line" : "lines"} removed.${highlighted ? ` ${highlighted} ${highlighted === 1 ? "highlight" : "highlights"}.` : ""}`;
});
function setLayout(v: "header" | "sidebar") {
  layout.value = v;
  try {
    localStorage.setItem("diff-viewer-layout", v);
  } catch {
    // ignore
  }
}

// Tours cover a single commit, not a range through the working tree.
const tourCommit = computed(() =>
  selectedDiff.value && selectedDiff.value !== "working" && selectedTo.value === "self"
    ? diffs.value.find((diff) => diff.id === selectedDiff.value)
    : undefined,
);
const tourAvailable = computed(() => !!tourCommit.value?.hasTour);

function markTour(hash: string) {
  const diff = diffs.value.find((d) => d.id === hash);
  if (diff) diff.hasTour = true;
}

const tourSelectionKey = computed(() =>
  props.isOpen && tourAvailable.value && selectedDiff.value
    ? `${props.cwd}\n${selectedDiff.value}`
    : "",
);

// Must be shallowRef, not ref: a deep reactive proxy over Monaco's internal
// object graph pegs the main thread. shallowRef tracks the create/dispose
// swap without proxying internals.
const modifiedEditor = shallowRef<Monaco.editor.IStandaloneCodeEditor | null>(null);

// --- Non-reactive refs (mirror React useRef) ---
let monacoMod: typeof Monaco | null = null;
const editorContainerRef = ref<HTMLDivElement | null>(null);
const mainRef = ref<HTMLDivElement | null>(null);
const textDiffRef = ref<HTMLElement | null>(null);
let diffEditor: Monaco.editor.IStandaloneDiffEditor | null = null;

// VoiceOver names each side by the file. Monaco clears a side's label on any
// diff option update that leaves it out, so every update carries it.
let diffAriaPath = "";
function updateDiffOptions(options: Monaco.editor.IDiffEditorOptions) {
  const labelled: Monaco.editor.IDiffEditorConstructionOptions = {
    splitViewDefaultRatio: splitViewRatioVal,
    ...options,
    originalAriaLabel: diffAriaPath ? `Before, ${diffAriaPath}` : "Before",
    modifiedAriaLabel: diffAriaPath ? `After, ${diffAriaPath}` : "After",
  };
  diffEditor?.updateOptions(labelled);
}
let saveTimeout: number | null = null;
let amendTimeout: number | null = null;
let hasShownKeyboardHint = false;
let keyboardHintTimer: number | null = null;
const navOrderRef = ref<string[]>([]);
let isMobileVal = isMobile.value;
let modeVal: ViewMode = mode.value;
let cwdVal = props.cwd;
let commitMessagesVal: GitCommitMessage[] = [];
let currentFileIsHeadCommit = false;
// Current split ratio for the active file. Monaco 0.44's updateOptions()
// resets splitViewDefaultRatio to 0.5 when omitted, so every
// updateDiffOptions() call must pass this along.
let splitViewRatioVal = 0.5;
let scheduleSaveFn: (() => void) | null = null;

// Shared comment-mode UX (click-to-comment, selection prompt, dialog state).
const {
  showCommentDialog,
  commentDialogOpens,
  commentPrompt,
  commentText,
  attach: attachComments,
  handleAddComment,
  openCommentFromPrompt,
  commentOnHighlight,
  reset: resetComments,
} = useMonacoComments({
  monaco: () => monacoMod,
  mode: () => modeVal,
  isMobile: () => isMobileVal,
  promptHost: () => mainRef.value,
  fileRef: commentFileRef,
  onSubmit: emitComment,
});

// Reference used in the quote header of a submitted comment: the file path,
// or "commit <hash> (<subject>)" for commit-message pseudo-files.
function commentFileRef(): string | null {
  if (!selectedFile.value) return null;
  if (isCommitMessageFile(selectedFile.value)) {
    const hash = commitHashFromPath(selectedFile.value);
    const msg = commitMessages.value.find((m) => m.hash === hash);
    return msg
      ? `commit ${hash.slice(0, 8)} (${truncateWithEllipsis(msg.subject, 40)})`
      : `commit ${hash.slice(0, 8)}`;
  }
  return selectedFile.value;
}

// --- Narrated review recording ---
// While recording (and until it is handed off) the viewer stays open, so the
// captured context always describes what the reviewer is looking at.
const containerRef = ref<HTMLElement | null>(null);

function commitLabel(id: string | null): string {
  if (!id) return "";
  if (id === "working") return "working changes";
  const commit = diffs.value.find((diff) => diff.id === id);
  const label = commit
    ? `${id.slice(0, 8)} ${truncateWithEllipsis(commit.message, 60)}`
    : id.slice(0, 8);
  return selectedTo.value === "working" ? `${label} → working tree` : label;
}

function reviewFileLabel(path: string): string {
  return isCommitMessageFile(path)
    ? `commit message ${commitHashFromPath(path).slice(0, 8)}`
    : path;
}

function lineSpan(first: number, last: number): string {
  return first === last ? `${first}` : `${first}–${last}`;
}

function monacoEditors(): Array<[Monaco.editor.ICodeEditor, ReviewSide]> {
  if (!diffEditor || loading.value || editorBlocked.value) return [];
  return [
    [diffEditor.getModifiedEditor(), "new"],
    [diffEditor.getOriginalEditor(), "old"],
  ];
}

const reviewContext: ReviewContext = {
  view() {
    const commit = commitLabel(selectedDiff.value);
    if (diffView.value === "tour") {
      return { where: `Tour · ${commit}`, mode: "tour", commit: selectedDiff.value ?? undefined };
    }
    const file = selectedFile.value ? reviewFileLabel(selectedFile.value) : undefined;
    return {
      where: ["Files", commit, file].filter(Boolean).join(" · "),
      mode: "files",
      commit: selectedDiff.value ?? undefined,
      file,
    };
  },
  pointAt(x, y, element) {
    if (diffView.value !== "files" || !selectedFile.value) return undefined;
    const file = reviewFileLabel(selectedFile.value);
    for (const [editor, side] of monacoEditors()) {
      if (!editor.getDomNode()?.contains(element)) continue;
      const line = editor.getTargetAtClientPoint(x, y)?.position?.lineNumber;
      const model = editor.getModel();
      if (!line || !model) return { where: `Files › ${file}`, file };
      return {
        where: `Files › ${file} ${side} ${line}`,
        file,
        side,
        line,
        text: collapse(model.getLineContent(line)),
      };
    }
    return undefined;
  },
  selection() {
    if (diffView.value !== "files" || !selectedFile.value) return undefined;
    const file = reviewFileLabel(selectedFile.value);
    for (const [editor, side] of monacoEditors()) {
      const selection = editor.getSelection();
      const model = editor.getModel();
      if (!selection || selection.isEmpty() || !model) continue;
      const text = model.getValueInRange(selection);
      if (!text.trim()) continue;
      const target: ReviewTarget = {
        where: `Files › ${file} ${side} ${lineSpan(selection.startLineNumber, selection.endLineNumber)}`,
        file,
        side,
        line: selection.startLineNumber,
        end_line: selection.endLineNumber,
        text: clipSelection(text),
      };
      return target;
    }
    // Selections elsewhere (sidebar, commit list) are ordinary DOM selections.
    return undefined;
  },
  onScreen() {
    if (diffView.value !== "files") return undefined;
    if (!selectedFile.value || !fileDiff.value) return [];
    const spans = monacoEditors().flatMap(([editor, side]) => {
      const ranges = editor.getVisibleRanges();
      if (!ranges.length || !editor.getModel()?.getValueLength()) return [];
      return [
        `${side} ${lineSpan(ranges[0].startLineNumber, ranges[ranges.length - 1].endLineNumber)}`,
      ];
    });
    const file = reviewFileLabel(selectedFile.value);
    return [spans.length ? `${file} (${spans.join(", ")})` : file];
  },
};

const review = useReviewRecording({
  root: () => containerRef.value,
  context: reviewContext,
  cwd: () => props.cwd,
  conversationId: () => props.recordingConversationId,
  startConversation: () => props.startReviewConversation?.(),
  followConversation: () => props.followReviewConversation?.() ?? (() => {}),
});
const reviewSupported =
  reviewRecordingSupported() && !!window.__SHELLEY_INIT__?.transcription_available;
const canRecord = computed(
  () => reviewSupported && !!(props.recordingConversationId || props.startReviewConversation),
);
const recordingLocked = computed(() => review.phase.value !== "idle");
// Where the recording in progress goes was settled when it started.
const startsConversation = computed(() =>
  recordingLocked.value ? review.startsConversation.value : !props.recordingConversationId,
);

// After recordingLocked: the immediate run may read it.
let tourRequestId = 0;
watch(
  tourSelectionKey,
  async (key) => {
    const requestId = ++tourRequestId;
    tourResponse.value = null;
    activeTourAnchor.value = null;
    expandedTourAnchors.value = new Set();
    tourError.value = null;
    tourLoading.value = false;
    tourCommentTarget.value = null;
    tourCommentText.value = "";
    if (!key || !selectedDiff.value) {
      diffView.value = "files";
      return;
    }

    // A tour landing mid-recording (selection is locked then) waits for a
    // click rather than yanking the view out from under the narration.
    if (!recordingLocked.value) diffView.value = "tour";
    tourLoading.value = true;
    try {
      const response = await api.getGitTour(props.cwd, selectedDiff.value);
      if (requestId !== tourRequestId) return;
      tourResponse.value = response;
    } catch (err) {
      if (requestId !== tourRequestId) return;
      tourError.value = `Failed to load commit tour: ${String(err)}`;
    } finally {
      if (requestId === tourRequestId) tourLoading.value = false;
    }
  },
  { immediate: true },
);
const closeTooltip = computed(() =>
  recordingLocked.value ? "Stop recording to close" : "Close (Esc)",
);

// Locked controls use aria-disabled, not disabled, so they keep pointer events
// and focus for the tooltip that says why. Tooltips here also depend on this
// template not re-rendering while one is open (PrimeVue's tooltip removes
// itself on update), which is why the live recording values go to their
// components as refs.
const dirTooltip = computed(() =>
  recordingLocked.value
    ? "Stop recording to change directory"
    : `Git directory: ${props.cwd}\nClick to change`,
);

function requestClose() {
  if (!recordingLocked.value) {
    loadDiffsRequestId++;
    loadFilesRequestId++;
    loadFileDiffRequestId++;
    emit("close");
  }
}

// The worker's conversation replaces this one underneath, so leave first;
// while a recording locks the viewer, open it alongside instead.
function openTourWorker(slug: string) {
  if (recordingLocked.value) {
    window.open(`/c/${slug}`, "_blank", "noopener");
    return;
  }
  emit("close");
  navigateToConversationSlug(slug);
}

function openDirPicker() {
  if (!recordingLocked.value) showDirPicker.value = true;
}

function emitComment(block: string) {
  review.note({ type: "comment", where: "Comment", text: block.trim() });
  emit("comment-text-change", block);
}

watch(
  () => props.isOpen,
  (open) => (open ? review.refresh() : review.abandon()),
  { immediate: true },
);

// Keep mirror values in sync.
watch(commitMessages, (v) => (commitMessagesVal = v), { immediate: true });
watch(
  () => props.cwd,
  (v) => (cwdVal = v),
  { immediate: true },
);

// Keep modeRef in sync + update editor readOnly when mode changes.
watch([mode, selectedFile, selectedDiff, selectedTo], () => {
  modeVal = mode.value;
  // Switching out of comment mode (or files) clears any pending selection prompt.
  commentPrompt.value = null;
  if (diffEditor && selectedFile.value && !isCommitMessageFile(selectedFile.value)) {
    const isWorkingView = selectedDiff.value === "working" || selectedTo.value === "working";
    const readOnly = !!fileDiff.value?.binary || mode.value === "comment" || !isWorkingView;
    // Only allow drag-and-drop of selected text in edit mode. In comment mode
    // (including editable commit messages) selecting text must not move it.
    const dragAndDrop = !fileDiff.value?.binary && mode.value === "edit";
    updateDiffOptions({ readOnly, dragAndDrop, splitViewDefaultRatio: splitViewRatioVal });
    diffEditor.getModifiedEditor().updateOptions({ readOnly, dragAndDrop });
  }
});

// Track viewport size.
function handleResize() {
  isMobile.value = window.innerWidth < 768;
}

// CommentDialog handles focus/recenter on open. Defer Monaco so linear text
// mode (a11y default under screen readers) can render first.
let monacoLoadStarted = false;
let monacoIdleHandle: number | null = null;
let monacoIdleUsesRIC = false;

function cancelScheduledMonacoLoad() {
  if (monacoIdleHandle === null) return;
  if (monacoIdleUsesRIC) window.cancelIdleCallback(monacoIdleHandle);
  else window.clearTimeout(monacoIdleHandle);
  monacoIdleHandle = null;
}

function startMonacoLoad() {
  monacoIdleHandle = null;
  if (monacoLoadStarted || monacoLoaded.value) return;
  monacoLoadStarted = true;
  loadMonaco()
    .then((monaco) => {
      monacoMod = monaco;
      monacoLoaded.value = true;
    })
    .catch((err) => {
      console.error("Failed to load Monaco:", err);
      error.value = "Failed to load diff editor";
    });
}

function scheduleMonacoLoad() {
  if (monacoLoadStarted || monacoLoaded.value || monacoIdleHandle !== null) return;
  // Linear semantic text renders now; expensive visual-editor setup waits for idle time.
  if (typeof window.requestIdleCallback === "function") {
    monacoIdleUsesRIC = true;
    monacoIdleHandle = window.requestIdleCallback(startMonacoLoad, { timeout: 500 });
  } else {
    monacoIdleUsesRIC = false;
    monacoIdleHandle = window.setTimeout(startMonacoLoad, 0);
  }
}

// Load Monaco when viewer opens.
watch(
  () => props.isOpen,
  (open) => {
    if (open) scheduleMonacoLoad();
    else cancelScheduledMonacoLoad();
  },
  { immediate: true },
);

// Show keyboard hint toast on first open (desktop only).
watch([() => props.isOpen, isMobile, fileDiff, diffView], () => {
  if (
    props.isOpen &&
    diffView.value === "files" &&
    !isMobile.value &&
    !hasShownKeyboardHint &&
    fileDiff.value
  ) {
    hasShownKeyboardHint = true;
    showKeyboardHint.value = true;
  }
});

// Auto-hide keyboard hint after 6 seconds.
watch(showKeyboardHint, (v) => {
  if (keyboardHintTimer) {
    clearTimeout(keyboardHintTimer);
    keyboardHintTimer = null;
  }
  if (v) {
    keyboardHintTimer = window.setTimeout(() => (showKeyboardHint.value = false), 6000);
  }
});

// Load diffs when viewer opens; reset state when it closes.
watch(
  [() => props.isOpen, () => props.cwd, () => props.initialCommit],
  () => {
    if (props.isOpen && props.cwd) {
      pendingInitialFile = props.initialFile;
      loadDiffs();
    } else if (!props.isOpen) {
      loadDiffsRequestId++;
      loadFilesRequestId++;
      loadFileDiffRequestId++;
      fileDiff.value = null;
      selectedFile.value = null;
      files.value = [];
      highlights.value = null;
      highlightsError.value = null;
      selectedDiff.value = null;
      selectedTo.value = "working";
      diffs.value = [];
      error.value = null;
      resetComments();
      tourCommentTarget.value = null;
      tourCommentText.value = "";
      commitMessages.value = [];
      amendStatus.value = "idle";
      if (amendTimeout) {
        clearTimeout(amendTimeout);
        amendTimeout = null;
      }
    }
  },
  { immediate: true },
);

// Load files when diff (or its `to` bound) is selected.
watch([selectedDiff, selectedTo, () => props.cwd], () => {
  if (selectedDiff.value && props.cwd) {
    loadFiles(selectedDiff.value);
  }
});

// Load file diff when file is selected.
watch([selectedDiff, selectedFile, selectedTo, () => props.cwd], () => {
  if (selectedDiff.value && selectedFile.value && props.cwd) {
    loadFileDiff(selectedDiff.value, selectedFile.value);
    currentChangeIndex.value = -1;
  }
});

// --- Create the Monaco diff editor ONCE per isOpen+monacoLoaded change. ---
// Recreating on file switch / viewport flip leaks monaco keybinding
// contributions, so model swaps + option updates happen in separate watchers.
function createEditor() {
  if (!props.isOpen || !monacoLoaded.value || !editorContainerRef.value || !monacoMod) return;
  if (diffEditor) return;
  const monaco = monacoMod;
  const initMobile = isMobileVal;
  diffEditor = monaco.editor.createDiffEditor(editorContainerRef.value, {
    theme: isDark.value ? "vs-dark" : "vs",
    readOnly: true,
    dragAndDrop: false,
    originalEditable: false,
    automaticLayout: true,
    renderSideBySide: !initMobile,
    enableSplitViewResizing: true,
    renderIndicators: true,
    renderMarginRevertIcon: false,
    lineNumbers: initMobile ? "off" : "on",
    minimap: { enabled: false },
    scrollBeyondLastLine: true,
    wordWrap: "on",
    maxComputationTime: 1000,
    glyphMargin: !initMobile,
    lineDecorationsWidth: initMobile
      ? MOBILE_LINE_DECORATIONS_WIDTH
      : DESKTOP_LINE_DECORATIONS_WIDTH,
    lineNumbersMinChars: initMobile ? 0 : 3,
    scrollbar: {
      verticalScrollbarSize: initMobile ? MOBILE_SCROLLBAR_SIZE : DESKTOP_VERTICAL_SCROLLBAR_SIZE,
      horizontalScrollbarSize: initMobile
        ? MOBILE_SCROLLBAR_SIZE
        : DESKTOP_HORIZONTAL_SCROLLBAR_SIZE,
    },
    overviewRulerLanes: initMobile ? MOBILE_OVERVIEW_RULER_LANES : DESKTOP_OVERVIEW_RULER_LANES,
    quickSuggestions: false,
    suggestOnTriggerCharacters: false,
    lightbulb: { enabled: monaco.editor.ShowLightbulbIconMode.Off },
    codeLens: false,
    contextmenu: false,
    links: false,
    folding: !initMobile,
    padding: initMobile ? { bottom: 80 } : undefined,
    accessibilitySupport: monacoAccessibilitySupport(),
  });
  stopFollowingScreenReader = followScreenReaderMode({ updateOptions: updateDiffOptions });

  const modEditor = diffEditor.getModifiedEditor();
  modifiedEditor.value = modEditor;

  // Comment-mode interactions (click-to-comment, selection prompt, hover
  // indicator) via the shared composable.
  commentsCleanup = attachComments(modEditor, editorContainerRef.value);

  // Single content change listener; branches on current file context.
  modEditor.onDidChangeModelContent(() => {
    if (currentFileIsHeadCommit) {
      if (amendTimeout) clearTimeout(amendTimeout);
      amendStatus.value = "saving";
      amendTimeout = window.setTimeout(async () => {
        const model = modEditor.getModel();
        if (!model) return;
        const newMessage = model.getValue();
        try {
          await api.amendGitMessage(cwdVal, newMessage);
          amendStatus.value = "saved";
          setTimeout(() => (amendStatus.value = "idle"), 2000);
        } catch {
          amendStatus.value = "error";
          setTimeout(() => (amendStatus.value = "idle"), 3000);
        }
      }, 1500);
    } else {
      scheduleSaveFn?.();
    }
  });
}
let commentsCleanup: (() => void) | null = null;
let highlightsCleanup: (() => void) | null = null;

function disposeEditor() {
  diffUpdateDisposable?.dispose();
  diffUpdateDisposable = null;
  if (!diffEditor) return;
  stopFollowingScreenReader?.();
  stopFollowingScreenReader = null;
  commentsCleanup?.();
  commentsCleanup = null;
  highlightsCleanup?.();
  highlightsCleanup = null;
  const model = diffEditor.getModel();
  diffEditor.dispose();
  model?.original.dispose();
  model?.modified.dispose();
  diffEditor = null;
  modifiedEditor.value = null;
}

// Keep this declaration above the immediate visual-mode watcher below. The
// watcher runs during setup and may dispose an editor before it is created.
let diffUpdateDisposable: Monaco.IDisposable | null = null;
let stopFollowingScreenReader: (() => void) | null = null;

// Create Monaco only for visual mode with a mounted, visible container.
// Text mode (incl. screen-reader default) never mounts Monaco — a hidden
// editor still injects blank a11y nodes VO+L/C will hit before the summary.
watch(
  [() => props.isOpen, monacoLoaded, readingMode],
  () => {
    if (!props.isOpen || !monacoLoaded.value || readingMode.value !== "visual") {
      disposeEditor();
      return;
    }
    // Double nextTick: v-if must mount editorContainerRef before createDiffEditor.
    nextTick(() => {
      nextTick(() => {
        createEditor();
        applyFileDiffToEditor();
      });
    });
  },
  { immediate: true, flush: "post" },
);

// Apply mobile-dependent layout options without recreating the editor.
watch(isMobile, (mob) => {
  isMobileVal = mob;
  if (!diffEditor) return;
  updateDiffOptions({
    renderSideBySide: !mob,
    lineNumbers: mob ? "off" : "on",
    glyphMargin: !mob,
    lineDecorationsWidth: mob ? MOBILE_LINE_DECORATIONS_WIDTH : DESKTOP_LINE_DECORATIONS_WIDTH,
    lineNumbersMinChars: mob ? 0 : 3,
    scrollbar: {
      verticalScrollbarSize: mob ? MOBILE_SCROLLBAR_SIZE : DESKTOP_VERTICAL_SCROLLBAR_SIZE,
      horizontalScrollbarSize: mob ? MOBILE_SCROLLBAR_SIZE : DESKTOP_HORIZONTAL_SCROLLBAR_SIZE,
    },
    overviewRulerLanes: mob ? MOBILE_OVERVIEW_RULER_LANES : DESKTOP_OVERVIEW_RULER_LANES,
    folding: !mob,
    padding: mob ? { bottom: 80 } : {},
    splitViewDefaultRatio: splitViewRatioVal,
  });
});

// Swap models into the existing editor when fileDiff changes.
function applyFileDiffToEditor() {
  if (
    readingMode.value !== "visual" ||
    !monacoLoaded.value ||
    !fileDiff.value ||
    !diffEditor ||
    !monacoMod
  ) {
    return;
  }
  if (editorBlocked.value) {
    highlightsCleanup?.();
    highlightsCleanup = null;
    commentPrompt.value = null;
    diffUpdateDisposable?.dispose();
    diffUpdateDisposable = null;
    const previous = diffEditor.getModel();
    diffEditor.setModel(null);
    previous?.original.dispose();
    previous?.modified.dispose();
    return;
  }
  const monaco = monacoMod;
  const fd = fileDiff.value;
  updateDiffOptions({
    wordWrap:
      (fd.oldBytes ?? fd.oldContent.length) + (fd.newBytes ?? fd.newContent.length) > 512 * 1024
        ? "off"
        : "on",
  });

  const isCommitMsg = isCommitMessageFile(fd.path);
  const commitHash = isCommitMsg ? commitHashFromPath(fd.path) : null;
  const isHeadCommit =
    isCommitMsg && commitMessagesVal.some((m) => m.hash === commitHash && m.isHead);
  currentFileIsHeadCommit = isHeadCommit;

  let language = "plaintext";
  if (!isCommitMsg) {
    const ext = "." + (fd.path.split(".").pop()?.toLowerCase() || "");
    const languages = monaco.languages.getLanguages();
    for (const lang of languages) {
      if (lang.extensions?.includes(ext)) {
        language = lang.id;
        break;
      }
    }
  }

  const timestamp = Date.now();
  const originalUri = monaco.Uri.file(`original-${timestamp}-${fd.path}`);
  const modifiedUri = monaco.Uri.file(`modified-${timestamp}-${fd.path}`);
  const originalModel = monaco.editor.createModel(fd.oldContent, language, originalUri);
  const modifiedModel = monaco.editor.createModel(fd.newContent, language, modifiedUri);

  const prev = diffEditor.getModel();
  highlightsCleanup?.();
  highlightsCleanup = null;
  diffEditor.setModel({ original: originalModel, modified: modifiedModel });
  diffAriaPath = fd.path;
  updateDiffOptions({});
  prev?.original.dispose();
  prev?.modified.dispose();

  const isWorkingView = selectedDiff.value === "working" || selectedTo.value === "working";
  const readOnly =
    !!fd.binary || (isCommitMsg ? !isHeadCommit : modeVal === "comment" || !isWorkingView);
  // Drag-and-drop of text only in edit mode (never on commit messages).
  const dragAndDrop = !fd.binary && !isCommitMsg && modeVal === "edit";
  // For new/deleted files one side is empty; shrink it so the non-empty
  // side gets most of the width instead of wasting half the screen.
  splitViewRatioVal = 0.5;
  if (fd.oldContent === "" && fd.newContent !== "") {
    splitViewRatioVal = EMPTY_SIDE_SPLIT_RATIO;
  } else if (fd.newContent === "" && fd.oldContent !== "") {
    splitViewRatioVal = 1 - EMPTY_SIDE_SPLIT_RATIO;
  }
  updateDiffOptions({
    readOnly,
    dragAndDrop,
    splitViewDefaultRatio: splitViewRatioVal,
  });
  diffEditor.getModifiedEditor().updateOptions({ readOnly, dragAndDrop });

  const fileHighlights = isCommitMsg ? [] : (highlightsByPath.value.get(fd.path) ?? []);
  if (fileHighlights.length > 0) {
    const editor = diffEditor.getModifiedEditor();
    highlightsCleanup = showHighlights(monaco, editor, fileHighlights, (highlight) =>
      commentOnHighlight(
        highlight.line,
        editor.getModel()?.getLineContent(highlight.line) ?? "",
        highlight.comment,
      ),
    );
  }
  // Open at the file's first highlight, else its first change.
  const revealLine = fileHighlights[0]?.line ?? null;

  let hasScrolledToFirstChange = false;
  const scrollToFirstChange = () => {
    if (hasScrolledToFirstChange || !diffEditor) return;
    const changes = diffEditor.getLineChanges();
    // Wait for the diff so its alignment doesn't shift the revealed line.
    if (changes && revealLine !== null) {
      hasScrolledToFirstChange = true;
      revealHighlight(revealLine);
    } else if (changes && changes.length > 0) {
      hasScrolledToFirstChange = true;
      const firstChange = changes[0];
      const targetLine = firstChange.modifiedStartLineNumber || 1;
      const editor = diffEditor.getModifiedEditor();
      editor.revealLineInCenter(targetLine);
      editor.setPosition({ lineNumber: targetLine, column: 1 });
    }
  };
  scrollToFirstChange();
  diffUpdateDisposable?.dispose();
  diffUpdateDisposable = diffEditor.onDidUpdateDiff(scrollToFirstChange);
}

watch([monacoLoaded, fileDiff, readingMode, showBinaryAsText], () => applyFileDiffToEditor(), {
  flush: "post",
});

function revealHighlight(line: number) {
  if (!diffEditor) return;
  const editor = diffEditor.getModifiedEditor();
  editor.revealLineInCenter(line);
  editor.setPosition({ lineNumber: line, column: 1 });
  // Change navigation continues from the highlight.
  const changes = diffEditor.getLineChanges() ?? [];
  let index = -1;
  for (let i = 0; i < changes.length; i++) {
    if ((changes[i].modifiedStartLineNumber || 1) <= line) index = i;
  }
  currentChangeIndex.value = index;
}

// --- Data loaders ---

// The commit to ask the server to list even when it is off the walk from
// HEAD. "working" (as in ?diff=working) names the working changes, which
// every listing has.
function listedCommit(initialCommit: string | undefined): string | undefined {
  return initialCommit === "working" ? undefined : initialCommit;
}

async function loadDiffs() {
  const requestId = ++loadDiffsRequestId;
  const cwd = props.cwd;
  const initialCommit = props.initialCommit;
  try {
    loading.value = true;
    error.value = null;
    const response = await api.getGitDiffs(cwd, listedCommit(initialCommit), false);
    if (requestId !== loadDiffsRequestId) return;
    diffs.value = response.diffs;
    gitRoot.value = response.gitRoot;

    const selection = defaultDiffSelection(response.diffs, initialCommit);
    if (selection) {
      selectedDiff.value = selection.selectedDiff;
      selectedTo.value = selection.selectedTo;
    }
  } catch (err) {
    if (requestId !== loadDiffsRequestId) return;
    const errStr = String(err);
    if (errStr.toLowerCase().includes("not a git repository")) {
      error.value = `Not a git repository: ${cwd}`;
    } else {
      error.value = `Failed to load diffs: ${errStr}`;
    }
  } finally {
    if (requestId === loadDiffsRequestId) loading.value = false;
  }
}

let commitStatsRequestId: number | null = null;
async function loadCommitStats() {
  const requestId = loadDiffsRequestId;
  if (commitStatsRequestId === requestId || !diffs.value.some((diff) => diff.statsLoaded === false))
    return;
  commitStatsRequestId = requestId;
  try {
    const response = await api.getGitDiffs(props.cwd, listedCommit(props.initialCommit));
    if (requestId !== loadDiffsRequestId) return;
    const byId = new Map(response.diffs.map((diff) => [diff.id, diff]));
    diffs.value = diffs.value.map((diff) => {
      const full = byId.get(diff.id);
      return full
        ? {
            ...diff,
            filesCount: full.filesCount,
            additions: full.additions,
            deletions: full.deletions,
            statsLoaded: full.statsLoaded,
          }
        : diff;
    });
  } catch (err) {
    if (requestId === loadDiffsRequestId) error.value = `Failed to load commit stats: ${err}`;
  } finally {
    if (commitStatsRequestId === requestId) commitStatsRequestId = null;
  }
}

async function loadFiles(diffId: string) {
  const requestId = ++loadFilesRequestId;
  const cwd = props.cwd;
  const toArg = diffId === "working" ? undefined : selectedTo.value;
  const initial = pendingInitialFile;
  pendingInitialFile = undefined;
  const filesPromise = api.getGitDiffFiles(diffId, cwd, toArg);
  const messagesPromise =
    diffId === "working"
      ? Promise.resolve<GitCommitMessage[]>([])
      : api.getGitCommitMessages(cwd, diffId, toArg).catch(() => []);
  // Highlights describe one commit, so they apply only to its own diff.
  const hasHighlights =
    toArg === "self" && !!diffs.value.find((diff) => diff.id === diffId)?.hasHighlights;
  const highlightsPromise = hasHighlights
    ? api.getGitHighlights(cwd, diffId).catch((err) => {
        if (requestId === loadFilesRequestId) highlightsError.value = String(err);
        return null;
      })
    : Promise.resolve(null);

  loadFileDiffRequestId++;
  selectedFile.value = null;
  fileDiff.value = null;
  highlights.value = null;
  highlightsError.value = null;
  try {
    loading.value = true;
    error.value = null;
    const msgs = await messagesPromise;
    if (requestId !== loadFilesRequestId) return;
    commitMessages.value = msgs;
    const commitFileEntries: GitFileInfo[] = msgs.map((msg) => ({
      path: COMMIT_MSG_PREFIX + msg.hash,
      status: "added" as const,
      additions: formatCommitMessage(msg).split("\n").length,
      deletions: 0,
      isGenerated: false,
    }));
    const pickFrom = (list: GitFileInfo[]) => {
      if (initial && list.some((file) => file.path === initial)) return initial;
      return list.length > 0 ? list[0].path : null;
    };
    if (commitFileEntries.length > 0 && (!initial || isCommitMessageFile(initial))) {
      files.value = commitFileEntries;
      selectedFile.value = pickFrom(commitFileEntries);
    }

    const [realFiles, loadedHighlights] = await Promise.all([filesPromise, highlightsPromise]);
    if (requestId !== loadFilesRequestId) return;
    highlights.value = loadedHighlights;
    const allFiles = [
      ...commitFileEntries,
      ...(loadedHighlights
        ? orderByHighlights(realFiles || [], loadedHighlights.files)
        : realFiles || []),
    ];
    files.value = allFiles;
    if (!selectedFile.value) selectedFile.value = pickFrom(allFiles);
  } catch (err) {
    if (requestId !== loadFilesRequestId) return;
    error.value = `Failed to load files: ${err}`;
  } finally {
    if (requestId === loadFilesRequestId) loading.value = false;
  }
}

async function loadFileDiff(diffId: string, filePath: string, asText = false) {
  const requestId = ++loadFileDiffRequestId;
  const cwd = props.cwd;
  const toArg = diffId === "working" ? undefined : selectedTo.value;
  try {
    loading.value = true;
    error.value = null;
    if (isCommitMessageFile(filePath)) {
      const hash = commitHashFromPath(filePath);
      const msg = commitMessages.value.find((m) => m.hash === hash);
      if (msg) {
        if (requestId !== loadFileDiffRequestId) return;
        fileDiff.value = { path: filePath, oldContent: "", newContent: formatCommitMessage(msg) };
      } else if (requestId === loadFileDiffRequestId) {
        error.value = "Commit message not found";
      }
      return;
    }
    const diffData = await api.getGitFileDiff(diffId, filePath, cwd, toArg, undefined, asText);
    if (requestId !== loadFileDiffRequestId) return;
    showBinaryAsText.value = asText;
    fileDiff.value = diffData;
  } catch (err) {
    if (requestId !== loadFileDiffRequestId) return;
    error.value = `Failed to load file diff: ${err}`;
  } finally {
    if (requestId === loadFileDiffRequestId) loading.value = false;
  }
}

// --- Navigation ---
// Moving to a file that swaps the panel under focus (too large, binary) would
// drop focus to <body>; the pendingFocusPath watcher announces and refocuses.
function keepFocusInContent(path: string) {
  if (mainRef.value?.contains(document.activeElement)) pendingFocusPath.value = path;
}

function goToNextFile(): boolean {
  const order = navOrderRef.value;
  if (order.length === 0 || !selectedFile.value) return false;
  const idx = order.indexOf(selectedFile.value);
  if (idx >= 0 && idx < order.length - 1) {
    selectedFile.value = order[idx + 1];
    currentChangeIndex.value = -1;
    keepFocusInContent(order[idx + 1]);
    return true;
  }
  return false;
}

function goToPreviousFile(): boolean {
  const order = navOrderRef.value;
  if (order.length === 0 || !selectedFile.value) return false;
  const idx = order.indexOf(selectedFile.value);
  if (idx > 0) {
    selectedFile.value = order[idx - 1];
    currentChangeIndex.value = -1;
    keepFocusInContent(order[idx - 1]);
    return true;
  }
  return false;
}

// Past the last change, the next file with its name spoken (the
// pendingFocusPath watcher), or "No more changes."
function changeWrapToNextFile() {
  const next = navOrderRef.value[navOrderRef.value.indexOf(selectedFile.value ?? "") + 1];
  if (next && goToNextFile()) pendingFocusPath.value = next;
  else announceA11y("No more changes.");
}
function changeWrapToPreviousFile() {
  const order = navOrderRef.value;
  const prev = order[order.indexOf(selectedFile.value ?? "") - 1];
  if (prev && goToPreviousFile()) pendingFocusPath.value = prev;
  else announceA11y("No earlier changes.");
}

// Linear text mode (the default): focus the change's first row, whose label
// starts with "Change N of M".
function focusTextChange(index: number) {
  currentChangeIndex.value = index;
  textDiffRef.value?.querySelector<HTMLElement>(`[data-change="${index}"]`)?.focus();
}

function usingTextDiff() {
  return readingMode.value === "text" || !monacoLoaded.value;
}

// Visual mode: move Monaco's cursor there and say which change it is.
function revealVisualChange(changes: Monaco.editor.ILineChange[], index: number) {
  const modEditor = diffEditor!.getModifiedEditor();
  const targetLine = changes[index].modifiedStartLineNumber || 1;
  modEditor.revealLineInCenter(targetLine);
  modEditor.setPosition({ lineNumber: targetLine, column: 1 });
  currentChangeIndex.value = index;
  announceA11y(
    `${describeChange(lineChangeRun(changes[index]), index, changes.length)}, ${selectedFile.value}.`,
  );
}

// Not on a change yet (a file just opened, or the view switched), "." starts
// at its first change and "," at its last. A binary or too-large file has no
// changes to show, so both keys pass over it.
function goToNextChange() {
  if (loading.value || !fileDiff.value) return;
  if (editorBlocked.value) {
    changeWrapToNextFile();
    return;
  }
  if (usingTextDiff()) {
    const next = currentChangeIndex.value + 1;
    if (next < textChangeRuns.value.length) focusTextChange(next);
    else changeWrapToNextFile();
    return;
  }
  if (!diffEditor) return;
  const changes = diffEditor.getLineChanges();
  if (!changes || changes.length === 0) {
    changeWrapToNextFile();
    return;
  }
  const nextIdx = currentChangeIndex.value + 1;
  if (nextIdx >= changes.length) {
    changeWrapToNextFile();
    return;
  }
  revealVisualChange(changes, nextIdx);
}

function goToPreviousChange() {
  if (loading.value || !fileDiff.value) return;
  if (editorBlocked.value) {
    changeWrapToPreviousFile();
    return;
  }
  if (usingTextDiff()) {
    const from =
      currentChangeIndex.value < 0 ? textChangeRuns.value.length : currentChangeIndex.value;
    const prev = from - 1;
    if (prev >= 0) focusTextChange(prev);
    else changeWrapToPreviousFile();
    return;
  }
  if (!diffEditor) return;
  const changes = diffEditor.getLineChanges();
  if (!changes || changes.length === 0) {
    changeWrapToPreviousFile();
    return;
  }
  const prevIdx = (currentChangeIndex.value < 0 ? changes.length : currentChangeIndex.value) - 1;
  if (prevIdx < 0) {
    changeWrapToPreviousFile();
    return;
  }
  revealVisualChange(changes, prevIdx);
}

// --- Save (edit mode) ---
async function saveCurrentFile() {
  const isWorkingView = selectedDiff.value === "working" || selectedTo.value === "working";
  if (
    !diffEditor ||
    !selectedFile.value ||
    isCommitMessageFile(selectedFile.value) ||
    !fileDiff.value ||
    fileDiff.value.binary ||
    modeVal !== "edit" ||
    !gitRoot.value ||
    !isWorkingView
  ) {
    return;
  }
  const modEditor = diffEditor.getModifiedEditor();
  const model = modEditor.getModel();
  if (!model) return;
  const content = model.getValue();
  const fullPath = gitRoot.value + "/" + selectedFile.value;
  try {
    saveStatus.value = "saving";
    const response = await fetch("/api/write-file", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ path: fullPath, content }),
    });
    if (response.ok) {
      saveStatus.value = "saved";
      setTimeout(() => (saveStatus.value = "idle"), 2000);
    } else {
      saveStatus.value = "error";
      setTimeout(() => (saveStatus.value = "idle"), 3000);
    }
  } catch (err) {
    console.error("Failed to save:", err);
    saveStatus.value = "error";
    setTimeout(() => (saveStatus.value = "idle"), 3000);
  }
}

function scheduleSave() {
  if (modeVal !== "edit") return;
  if (saveTimeout) clearTimeout(saveTimeout);
  saveTimeout = window.setTimeout(() => {
    saveCurrentFile();
    saveTimeout = null;
  }, 1000);
}
scheduleSaveFn = scheduleSave;

function saveImmediately() {
  if (saveTimeout) {
    clearTimeout(saveTimeout);
    saveTimeout = null;
  }
  saveCurrentFile();
}

// Announce save and amend outcomes to screen readers.
watch(saveStatus, (status) => {
  if (status === "saved") announceA11y("Saved.");
  else if (status === "error") announceA11y("Error saving.", "assertive");
});
watch(amendStatus, (status) => {
  if (status === "saved") announceA11y("Commit message amended.");
  else if (status === "error") announceA11y("Error amending commit message.", "assertive");
});

// --- Theme sync ---
watch(
  [monacoLoaded, isDark],
  ([loaded, dark]) => {
    if (loaded && monacoMod) monacoMod.editor.setTheme(dark ? "vs-dark" : "vs");
  },
  { immediate: true },
);

// --- Escape stack + focus trap ---
function shouldHandleEscape(): boolean {
  // If Monaco's find widget is open, let Monaco close it instead of DiffViewer.
  return !editorContainerRef.value?.querySelector(".find-widget.visible");
}

function handleEscape() {
  if (tourCommentTarget.value) {
    tourCommentTarget.value = null;
  } else if (showCommentDialog.value) {
    showCommentDialog.value = null;
  } else {
    requestClose();
  }
}

function onDialogKeydown(e: KeyboardEvent) {
  if (isTopModal(handleEscape)) trapFocusOnTab(containerRef.value, e);
}

// --- Keyboard shortcuts (capture phase) ---
function handleKeyDown(e: KeyboardEvent) {
  if (!isTopModal(handleEscape)) return;
  if (diffView.value === "tour") return;
  if ((e.ctrlKey || e.metaKey) && e.key === "s") {
    e.preventDefault();
    saveImmediately();
    return;
  }
  // Route Ctrl/Cmd+F to Monaco's find widget instead of browser find.
  if ((e.ctrlKey || e.metaKey) && e.key === "f") {
    if (diffEditor && !editorBlocked.value) {
      e.preventDefault();
      e.stopPropagation();
      const modEditor = diffEditor.getModifiedEditor();
      modEditor.focus();
      modEditor.trigger("keyboard", "actions.find", null);
    }
    return;
  }
  // When Monaco's find widget is open, let all non-modifier keys pass through.
  const findWidget = editorContainerRef.value?.querySelector(".find-widget.visible");
  if (findWidget) return;
  // Intercept PageUp/PageDown to scroll the diff editor.
  if (e.key === "PageUp" || e.key === "PageDown") {
    if (diffEditor && !editorBlocked.value) {
      e.preventDefault();
      e.stopPropagation();
      const modEditor = diffEditor.getModifiedEditor();
      modEditor.trigger("keyboard", e.key === "PageUp" ? "cursorPageUp" : "cursorPageDown", null);
    }
    return;
  }
  // Comment mode navigation (only when comment dialogs are closed). A text
  // field (Filter files, say) keeps its keys; Monaco's read-only editor does not.
  const target = e.target instanceof HTMLElement ? e.target : null;
  const typing =
    !!target &&
    !target.closest(".monaco-editor") &&
    (target.tagName === "INPUT" || target.tagName === "TEXTAREA" || target.isContentEditable);
  if (mode.value === "comment" && !showCommentDialog.value && !tourCommentTarget.value && !typing) {
    if (e.key === ".") {
      e.preventDefault();
      goToNextChange();
      return;
    } else if (e.key === ",") {
      e.preventDefault();
      goToPreviousChange();
      return;
    } else if (e.key === ">") {
      e.preventDefault();
      goToNextFile();
      return;
    } else if (e.key === "<") {
      e.preventDefault();
      goToPreviousFile();
      return;
    }
  }
}

watch(
  () => props.isOpen,
  (open) => {
    popModalEscape(handleEscape);
    window.removeEventListener("keydown", handleKeyDown, true);
    if (open) {
      pushModalEscape(handleEscape, {
        shouldHandle: shouldHandleEscape,
        container: () => containerRef.value,
      });
      window.addEventListener("keydown", handleKeyDown, true);
      void nextTick(() => {
        if (containerRef.value && !containerRef.value.contains(document.activeElement)) {
          containerRef.value.focus();
        }
      });
    }
  },
  { immediate: true },
);

// --- Tree entries + nav order (computed; stable hook order) ---
const treeEntries = computed<DiffFileTreeEntry[]>(() => {
  const msgByHash = new Map(commitMessages.value.map((m) => [m.hash, m]));
  const subjectCounts = new Map<string, number>();
  for (const f of files.value) {
    if (!isCommitMessageFile(f.path)) continue;
    const hash = commitHashFromPath(f.path);
    const msg = msgByHash.get(hash);
    const subject = msg ? msg.subject : hash.slice(0, 8);
    subjectCounts.set(subject, (subjectCounts.get(subject) ?? 0) + 1);
  }
  return files.value.map((f) => {
    if (isCommitMessageFile(f.path)) {
      const hash = commitHashFromPath(f.path);
      const msg = msgByHash.get(hash);
      const subject = msg ? msg.subject : hash.slice(0, 8);
      const shortHash = hash.slice(0, 8);
      const collides = (subjectCounts.get(subject) ?? 0) > 1;
      const leaf = collides ? `${subject} (${shortHash})` : subject;
      return {
        realPath: f.path,
        treePath: [COMMIT_MESSAGES_DIR, leaf],
        decoration: msg?.isHead ? "HEAD" : undefined,
        decorationTitle: msg?.isHead ? `${hash} (HEAD)` : undefined,
      };
    }
    return {
      realPath: f.path,
      treePath: f.path.split("/"),
      status: f.status,
      oldPath: f.oldPath,
      additions: f.additions,
      deletions: f.deletions,
      highlightCount: highlightsByPath.value.get(f.path)?.length,
    };
  });
});

const navOrder = computed(() =>
  highlights.value ? orderedRealPathOrder(treeEntries.value) : treeRealPathOrder(treeEntries.value),
);
watch(navOrder, (v) => (navOrderRef.value = v), { immediate: true });

const tourContents = computed(() =>
  tourResponse.value
    ? buildTourContents(tourResponse.value.tour, selectedTourCommitMessage.value !== null)
    : [],
);

function scrollToTourAnchor(anchor: string) {
  tourViewRef.value?.scrollToAnchor(anchor);
}

function setTourExpanded(anchor: string, expanded: boolean) {
  if (expanded) expandedTourAnchors.value.add(anchor);
  else expandedTourAnchors.value.delete(anchor);
}

function handleTourActiveAnchor(anchor: string) {
  activeTourAnchor.value = anchor;
  nextTick(revealActiveTourContents);
}

function revealActiveTourContents() {
  const container = tourContentsScrollRef.value;
  const anchor = activeTourAnchor.value;
  if (!container || !anchor) return;
  const button = Array.from(container.querySelectorAll<HTMLElement>("[data-tour-target]")).find(
    (element) => element.dataset.tourTarget === anchor,
  );
  if (!button) return;

  const containerRect = container.getBoundingClientRect();
  const buttonRect = button.getBoundingClientRect();
  const edgePadding = 4;
  if (buttonRect.top < containerRect.top + edgePadding) {
    container.scrollTop -= containerRect.top + edgePadding - buttonRect.top;
  } else if (buttonRect.bottom > containerRect.bottom - edgePadding) {
    container.scrollTop += buttonRect.bottom - containerRect.bottom + edgePadding;
  }
}

watch(tourContentsScrollRef, (container) => {
  tourContentsResizeObserver?.disconnect();
  if (container) tourContentsResizeObserver?.observe(container);
});
watch(layout, () => nextTick(revealActiveTourContents), { flush: "post" });

// Title for the sidebar layout's header.
const currentTitleText = computed<string | null>(() => {
  if (diffView.value === "tour") {
    return tourResponse.value?.tour.title || selectedDiff.value?.slice(0, 8) || null;
  }
  const sf = selectedFile.value;
  if (!sf) return null;
  if (isCommitMessageFile(sf)) {
    const hash = commitHashFromPath(sf);
    const msg = commitMessages.value.find((m) => m.hash === hash);
    const subject = msg ? msg.subject : hash.slice(0, 8);
    return msg?.isHead ? `${subject} — HEAD` : subject;
  }
  return sf;
});
const currentTitleTooltip = computed<string | null>(() => {
  if (diffView.value === "tour") {
    const commit = diffs.value.find((diff) => diff.id === selectedDiff.value);
    return commit ? `${commit.id}\n\n${commit.message}` : selectedDiff.value;
  }
  const sf = selectedFile.value;
  if (!sf) return null;
  if (isCommitMessageFile(sf)) {
    const hash = commitHashFromPath(sf);
    const msg = commitMessages.value.find((m) => m.hash === hash);
    const subject = msg ? msg.subject : hash.slice(0, 8);
    return msg?.isHead ? `${hash} (HEAD)\n\n${subject}` : `${hash}\n\n${subject}`;
  }
  return sf;
});

const currentFileIndex = computed(() => navOrder.value.indexOf(selectedFile.value ?? ""));
const hasNextFile = computed(
  () => currentFileIndex.value >= 0 && currentFileIndex.value < navOrder.value.length - 1,
);
const hasPrevFile = computed(() => currentFileIndex.value > 0);

const fileIndexIndicator = computed(() =>
  navOrder.value.length > 1 && currentFileIndex.value >= 0
    ? `(${currentFileIndex.value + 1}/${navOrder.value.length})`
    : null,
);

function getStatusSymbol(status: string): string {
  switch (status) {
    case "added":
      return "+";
    case "deleted":
      return "-";
    case "modified":
      return "~";
    default:
      return "";
  }
}

function fileOptionLabel(file: GitFileInfo): string {
  if (isCommitMessageFile(file.path)) {
    const hash = commitHashFromPath(file.path);
    const msg = commitMessages.value.find((m) => m.hash === hash);
    const label = msg ? `📝 ${truncateWithEllipsis(msg.subject, 50)}` : `📝 ${hash.slice(0, 8)}`;
    return label + (msg?.isHead ? " [HEAD]" : "");
  }
  let label = `${getStatusSymbol(file.status)} ${file.path}`;
  if (file.oldPath) label += `, renamed from ${file.oldPath}`;
  if (file.additions > 0) label += ` (+${file.additions})`;
  if (file.deletions > 0) label += ` (-${file.deletions})`;
  if (file.isGenerated) label += " [generated]";
  const count = highlightsByPath.value.get(file.path)?.length ?? 0;
  if (count > 0) label += `, ${count} ${count === 1 ? "highlight" : "highlights"}`;
  return label;
}

// After Enter/click on a tree file, focus the content once that file's diff
// has loaded (load is async via selectedFile watch).
const pendingFocusPath = ref<string | null>(null);

function onFileTreeSelect(path: string) {
  selectedFile.value = path;
  pendingFocusPath.value = path;
}

watch([fileDiff, loading, selectedFile], () => {
  const want = pendingFocusPath.value;
  if (!want || loading.value || selectedFile.value !== want) return;
  if (!fileDiff.value) return;
  pendingFocusPath.value = null;
  nextTick(() => {
    if (fileDiff.value?.tooLarge) {
      announceA11y(`${want}, too large to display.`);
      largePanelRef.value?.focus();
      return;
    }
    if (binaryPanel.value) {
      announceA11y(`${want}, binary file.`);
      binaryPanelRef.value?.focus();
      return;
    }
    const useText = readingMode.value === "text" || !monacoLoaded.value;
    announceA11y(`${want}, ${useText ? "text" : "visual"} diff.`);
    if (useText) textDiffRef.value?.focus();
    else mainRef.value?.focus();
  });
});

// --- Sidebar commit list ---
const sidebarCommits = computed<GitDiffInfo[]>(() => {
  const list: GitDiffInfo[] = [];
  const working = diffs.value.find((d) => d.id === "working");
  if (working) list.push(working);
  const commitsOnly = diffs.value.filter((d) => d.id !== "working");
  const mergeBaseIdx = commitsOnly.findIndex((d) => d.isMergeBase);
  if (mergeBaseIdx >= 0) {
    // Show the whole stack down to (and including) the merge-base.
    list.push(...commitsOnly.slice(0, mergeBaseIdx + 1));
  } else {
    // No merge-base in the window (no upstream, or a stack too deep for
    // the server's cap): show everything the server returned, which is
    // already bounded.
    list.push(...commitsOnly);
  }
  return list;
});

const sidebarSelIdx = computed(() =>
  selectedDiff.value ? sidebarCommits.value.findIndex((d) => d.id === selectedDiff.value) : -1,
);
watch(
  [sidebarSelIdx, () => sidebarCommits.value.length],
  ([selIdx, len]) => {
    if (selIdx >= 0) focusedCommitIdx.value = selIdx;
    else if (focusedCommitIdx.value >= len) focusedCommitIdx.value = Math.max(0, len - 1);
  },
  { immediate: true },
);
function commitOptionTabIndex(idx: number): number {
  const active =
    focusedCommitIdx.value >= 0 && focusedCommitIdx.value < sidebarCommits.value.length
      ? focusedCommitIdx.value
      : 0;
  return idx === active ? 0 : -1;
}
function onCommitListKeydown(e: KeyboardEvent) {
  const count = sidebarCommits.value.length;
  if (count === 0) return;
  let nextIdx: number | null = null;
  if (e.key === "ArrowDown") nextIdx = Math.min(count - 1, focusedCommitIdx.value + 1);
  else if (e.key === "ArrowUp") nextIdx = Math.max(0, focusedCommitIdx.value - 1);
  else if (e.key === "Home") nextIdx = 0;
  else if (e.key === "End") nextIdx = count - 1;
  if (nextIdx === null) return;
  e.preventDefault();
  focusedCommitIdx.value = nextIdx;
  const target = commitListRef.value?.querySelector<HTMLButtonElement>(
    `button[data-commit-index="${nextIdx}"]`,
  );
  target?.focus();
}
function inSidebarRange(idx: number): boolean {
  if (sidebarSelIdx.value < 0) return false;
  if (selectedDiff.value === "working") return idx === sidebarSelIdx.value;
  if (selectedTo.value === "self") return idx === sidebarSelIdx.value;
  return idx >= 0 && idx <= sidebarSelIdx.value;
}
function commitItemClass(d: GitDiffInfo, idx: number): string {
  const isWorking = d.id === "working";
  const isSelected = selectedDiff.value === d.id;
  const inRange = inSidebarRange(idx);
  return [
    "diff-viewer-commit-list-item",
    isSelected && "selected",
    inRange && "in-range",
    isWorking && "working",
  ]
    .filter(Boolean)
    .join(" ");
}
function commitRefClass(ref: string): string {
  return `diff-viewer-commit-list-ref${ref === "HEAD" ? " head" : ""}${
    ref.includes("/") ? " remote" : ""
  }`;
}
function onCommitListClick(d: GitDiffInfo) {
  if (d.id === "working") {
    selectedDiff.value = "working";
  } else {
    selectedDiff.value = d.id;
  }
}

// --- Event handlers from child components ---
function selectSidebarFile(path: string) {
  selectedFile.value = path;
  diffView.value = "files";
  pendingFocusPath.value = path;
}

function openTourComment(target: TourCommentTarget) {
  resetComments();
  tourCommentTarget.value = target;
  tourCommentText.value = "";
  tourCommentDialogOpens.value++;
}

function handleAddTourComment() {
  if (!tourCommentTarget.value || !tourCommentText.value.trim()) return;
  emitComment(buildTourCommentBlock(tourCommentTarget.value, tourCommentText.value));
  tourCommentTarget.value = null;
  tourCommentText.value = "";
}

function onCommitChange(diff: string, to: "working" | "self") {
  selectedDiff.value = diff;
  selectedTo.value = to;
}
function onDirSelect(path: string) {
  emit("cwd-change", path);
  showDirPicker.value = false;
}

// --- Lifecycle ---
onMounted(() => {
  tourContentsResizeObserver = new ResizeObserver(revealActiveTourContents);
  if (tourContentsScrollRef.value) tourContentsResizeObserver.observe(tourContentsScrollRef.value);
  window.addEventListener("resize", handleResize);
});
onUnmounted(() => {
  popModalEscape(handleEscape);
  cancelScheduledMonacoLoad();
  tourContentsResizeObserver?.disconnect();
  window.removeEventListener("resize", handleResize);
  window.removeEventListener("keydown", handleKeyDown, true);
  diffUpdateDisposable?.dispose();
  if (saveTimeout) clearTimeout(saveTimeout);
  if (amendTimeout) clearTimeout(amendTimeout);
  if (keyboardHintTimer) clearTimeout(keyboardHintTimer);
  disposeEditor();
});
</script>
