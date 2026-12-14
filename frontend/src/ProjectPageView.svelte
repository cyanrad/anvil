<script lang="ts">
  import IconButton from './IconButton.svelte';
  import { onDestroy, onMount, untrack } from 'svelte';
  import {
    DeleteProjectPage,
    ListProjectPages,
    UpsertProjectPage,
  } from '../bindings/steel/internal/store/store.js';
  import type { Project, ProjectPage } from '../bindings/steel/internal/store/models.js';
  import { findPageByWikiTarget, quickSwitchPages } from './wikiLinks.js';
  import {
    canGoBack,
    canGoForward,
    createPageHistory,
    prunePageHistory,
    pushPageHistory,
    stepPageHistory,
    type PageHistory,
  } from './pageHistory.js';
  import MarkdownLiveEditor from './MarkdownLiveEditor.svelte';
  import ArchitectureDiagram from './ArchitectureDiagram.svelte';
  import DocHistoryDrawer from './DocHistoryDrawer.svelte';
  import FindBar from './FindBar.svelte';
  import {
    extractSelectionQuery,
    findNearestMatchIndex,
    findTextMatches,
    stepMatchIndex,
  } from './textSearch.js';

  let {
    project,
    pagesRevision = 0,
  }: {
    project: Project;
    pagesRevision?: number;
  } = $props();

  let pages = $state<ProjectPage[]>([]);
  let activePageId = $state<string>('');
  let draftTitle = $state('');
  let draftContent = $state('');
  let filesOpen = $state(true);
  let diagramOpen = $state(false);
  let recentPageIds = $state<string[]>([]);
  let navHistory = $state<PageHistory>(createPageHistory());
  let quickSwitchOpen = $state(false);
  let historyOpen = $state(false);
  let localHistoryRevision = $state(0);
  let findOpen = $state(false);
  let findQuery = $state('');
  let findCaseSensitive = $state(false);
  let findActiveIndex = $state(-1);
  let findBarRef: ReturnType<typeof FindBar> | undefined = $state();
  let quickSwitchQuery = $state('');
  let quickSwitchIndex = $state(0);
  let quickSwitchInputEl: HTMLInputElement | undefined = $state();
  let titleInputEl: HTMLInputElement | undefined = $state();
  let editorRef: MarkdownLiveEditor | undefined = $state();
  let loading = $state(false);

  let saveTimer: ReturnType<typeof setTimeout> | undefined;
  let dirtyPageId = '';
  let dirtyTitle = '';
  let dirtyContent = '';
  let savingPageId = '';
  let saveInFlight: Promise<void> | null = null;
  let localEditSeq = 0;
  let loadedProjectId = '';
  let loadSeq = 0;

  const activePage = $derived(pages.find((p) => p.id === activePageId) ?? null);
  const existingPageIds = $derived(new Set(pages.map((p) => p.id)));
  const canNavigateBack = $derived(canGoBack(navHistory, existingPageIds));
  const canNavigateForward = $derived(canGoForward(navHistory, existingPageIds));
  const quickSwitchResults = $derived(quickSwitchPages(pages, recentPageIds, quickSwitchQuery, 5));
  const quickSwitchCanCreate = $derived.by(() => {
    const q = quickSwitchQuery.trim();
    if (!q) return false;
    return !findPageByWikiTarget(pages, q);
  });

  const recentStorageKey = (pid: string): string => `steel.kb.recent.${pid}`;

  const loadRecentVisits = (pid: string): string[] => {
    try {
      const raw = localStorage.getItem(recentStorageKey(pid));
      if (!raw) return [];
      const parsed = JSON.parse(raw);
      return Array.isArray(parsed) ? parsed.filter((v): v is string => typeof v === 'string') : [];
    } catch {
      return [];
    }
  };

  const recordVisit = (pid: string, pageId: string): void => {
    if (!pid || !pageId) return;
    const next = [pageId, ...recentPageIds.filter((id) => id !== pageId)].slice(0, 20);
    recentPageIds = next;
    try {
      localStorage.setItem(recentStorageKey(pid), JSON.stringify(next));
    } catch {
      // Ignore storage quota errors.
    }
  };

  const flushSave = async (): Promise<void> => {
    if (saveTimer) {
      clearTimeout(saveTimer);
      saveTimer = undefined;
    }
    if (saveInFlight) {
      await saveInFlight;
    }
    if (!dirtyPageId || !project?.id) return;

    const runSave = async (): Promise<void> => {
      while (dirtyPageId && project?.id) {
        const targetId = dirtyPageId;
        const titleToSave = dirtyTitle.trim() || 'Untitled';
        const contentToSave = dirtyContent;
        const editSeqAtStart = localEditSeq;
        dirtyPageId = '';
        savingPageId = targetId;

        try {
          const saved = await UpsertProjectPage(project.id, {
            id: targetId,
            title: titleToSave,
            content: contentToSave,
            author: 'user',
          });
          pages = pages.map((p) => (p.id === saved.id ? saved : p));
          localHistoryRevision += 1;
          if (
            activePageId === saved.id &&
            dirtyPageId !== saved.id &&
            localEditSeq === editSeqAtStart
          ) {
            draftTitle = saved.title;
          }
        } catch (err) {
          console.error(err);
          break;
        } finally {
          if (savingPageId === targetId) {
            savingPageId = '';
          }
        }
      }
    };

    const p = runSave();
    saveInFlight = p;
    try {
      await p;
    } finally {
      if (saveInFlight === p) {
        saveInFlight = null;
      }
    }
  };

  const scheduleSave = (pageId: string, title: string, content: string): void => {
    localEditSeq += 1;
    dirtyPageId = pageId;
    dirtyTitle = title;
    dirtyContent = content;
    if (saveTimer) clearTimeout(saveTimer);
    saveTimer = setTimeout(() => {
      void flushSave();
    }, 450);
  };

  const selectPage = async (page: ProjectPage, pushToHistory = true): Promise<void> => {
    diagramOpen = false;
    if (page.id === activePageId) {
      recordVisit(project.id, page.id);
      if (pushToHistory) {
        navHistory = pushPageHistory(navHistory, page.id);
      }
      return;
    }
    loadSeq += 1;
    await flushSave();
    activePageId = page.id;
    draftTitle = page.title;
    draftContent = page.content;
    recordVisit(project.id, page.id);
    if (pushToHistory) {
      navHistory = pushPageHistory(navHistory, page.id);
    }
  };

  const navigateHistory = async (direction: 'back' | 'forward'): Promise<void> => {
    const stepped = stepPageHistory(navHistory, direction, existingPageIds);
    if (!stepped.pageId) return;
    const target = pages.find((p) => p.id === stepped.pageId);
    if (!target) return;
    navHistory = stepped.history;
    await selectPage(target, false);
  };

  const loadPages = async (pid: string, keepActiveId?: string): Promise<void> => {
    const seq = ++loadSeq;
    const startEditSeq = localEditSeq;
    loading = pages.length === 0;
    try {
      const list = (await ListProjectPages(pid)) ?? [];
      if (seq !== loadSeq) return;
      pages = list;
      const preferredId = keepActiveId || recentPageIds[0];
      const desired =
        list.find((p) => p.id === preferredId) ??
        list.find((p) => p.isIndex) ??
        list[0] ??
        null;

      if (desired) {
        const changedPage = activePageId !== desired.id;
        if (changedPage) {
          activePageId = desired.id;
          recordVisit(pid, desired.id);
        }
        if (navHistory.entries.length === 0) {
          navHistory = createPageHistory(desired.id);
        } else if (changedPage) {
          navHistory = pushPageHistory(navHistory, desired.id);
        }
        // Only overwrite the editor buffer if switching pages or if no local edits/saves happened for this page.
        const hasLocalPending =
          dirtyPageId === desired.id ||
          savingPageId === desired.id ||
          (!changedPage && localEditSeq !== startEditSeq);
        if (changedPage || !hasLocalPending) {
          if (draftTitle !== desired.title) draftTitle = desired.title;
          if (draftContent !== desired.content) draftContent = desired.content;
        }
      } else {
        activePageId = '';
        draftTitle = '';
        draftContent = '';
        navHistory = createPageHistory();
      }
    } catch (err) {
      console.error(err);
    } finally {
      if (seq === loadSeq) {
        loading = false;
      }
    }
  };

  // Load pages when project changes or when an agent updates pages via MCP (`pagesRevision`).
  $effect(() => {
    const pid = project.id;
    const _rev = pagesRevision;
    void _rev;
    if (!pid) return;

    if (pid !== loadedProjectId) {
      loadedProjectId = pid;
      diagramOpen = false;
      recentPageIds = loadRecentVisits(pid);
      navHistory = createPageHistory();
      quickSwitchOpen = false;
      void flushSave().then(() => loadPages(pid));
    } else {
      const currentActiveId = untrack(() => activePageId);
      void loadPages(pid, currentActiveId);
    }
  });

  onDestroy(() => {
    loadSeq += 1;
    void flushSave();
  });

  const handleContentChange = (nextContent: string): void => {
    draftContent = nextContent;
    if (!activePageId) return;
    scheduleSave(activePageId, draftTitle, nextContent);
  };

  const handleTitleInput = (nextTitle: string): void => {
    draftTitle = nextTitle;
    if (!activePageId) return;
    scheduleSave(activePageId, nextTitle, draftContent);
  };

  const handleEditorOpenWikiLink = (target: string): void => {
    void handleOpenWikiLink(target);
  };

  const handleEditorSaveShortcut = (): void => {
    void flushSave();
  };

  const handleOpenWikiLink = async (targetTitle: string): Promise<void> => {
    diagramOpen = false;
    const trimmed = targetTitle.trim();
    if (!trimmed) return;

    await flushSave();
    const existing = findPageByWikiTarget(pages, trimmed);
    if (existing) {
      await selectPage(existing);
      return;
    }

    // Obsidian-style: clicking a [[New Page]] link creates and opens it seamlessly.
    loadSeq += 1;
    try {
      const created = await UpsertProjectPage(project.id, {
        id: '',
        title: trimmed,
        content: '',
        author: 'user',
      });
      localHistoryRevision += 1;
      pages = [...pages, created].sort((a, b) => {
        if (a.isIndex !== b.isIndex) return a.isIndex ? -1 : 1;
        return a.title.localeCompare(b.title);
      });
      activePageId = created.id;
      draftTitle = created.title;
      draftContent = created.content;
      recordVisit(project.id, created.id);
      navHistory = pushPageHistory(navHistory, created.id);
    } catch (err) {
      console.error(err);
    }
  };

  const createNewPage = async (): Promise<void> => {
    diagramOpen = false;
    loadSeq += 1;
    await flushSave();
    let title = 'Untitled';
    let idx = 2;
    while (findPageByWikiTarget(pages, title)) {
      title = `Untitled ${idx++}`;
    }
    try {
      const created = await UpsertProjectPage(project.id, {
        id: '',
        title,
        content: '',
        author: 'user',
      });
      localHistoryRevision += 1;
      pages = [...pages, created].sort((a, b) => {
        if (a.isIndex !== b.isIndex) return a.isIndex ? -1 : 1;
        return a.title.localeCompare(b.title);
      });
      activePageId = created.id;
      draftTitle = created.title;
      draftContent = created.content;
      recordVisit(project.id, created.id);
      navHistory = pushPageHistory(navHistory, created.id);
      requestAnimationFrame(() => {
        titleInputEl?.focus();
        titleInputEl?.select();
      });
    } catch (err) {
      console.error(err);
    }
  };

  const goHomePage = async (): Promise<void> => {
    const home = pages.find((p) => p.isIndex) ?? pages[0];
    if (home) {
      await selectPage(home);
    }
  };

  const openQuickSwitch = (): void => {
    quickSwitchOpen = true;
    quickSwitchQuery = '';
    quickSwitchIndex = 0;
    requestAnimationFrame(() => {
      quickSwitchInputEl?.focus();
    });
  };

  const closeQuickSwitch = (refocusEditor = true): void => {
    quickSwitchOpen = false;
    quickSwitchQuery = '';
    quickSwitchIndex = 0;
    if (refocusEditor) {
      requestAnimationFrame(() => editorRef?.focus());
    }
  };

  const quickSwitchTotalItems = (): number =>
    quickSwitchResults.length + (quickSwitchCanCreate ? 1 : 0);

  const commitQuickSwitchSelection = async (index = quickSwitchIndex): Promise<void> => {
    if (index >= 0 && index < quickSwitchResults.length) {
      const target = quickSwitchResults[index];
      closeQuickSwitch(false);
      await selectPage(target);
      requestAnimationFrame(() => editorRef?.focus());
      return;
    }
    if (quickSwitchCanCreate && quickSwitchQuery.trim()) {
      const title = quickSwitchQuery.trim();
      closeQuickSwitch(false);
      await handleOpenWikiLink(title);
      requestAnimationFrame(() => editorRef?.focus());
    }
  };

  const handleQuickSwitchKeydown = (e: KeyboardEvent): void => {
    const total = quickSwitchTotalItems();
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      closeQuickSwitch(true);
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      if (total > 0) quickSwitchIndex = (quickSwitchIndex + 1) % total;
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (total > 0) quickSwitchIndex = (quickSwitchIndex - 1 + total) % total;
    } else if (e.key === 'Enter') {
      e.preventDefault();
      void commitQuickSwitchSelection();
    }
  };

  const openDocHistory = async (): Promise<void> => {
    quickSwitchOpen = false;
    findOpen = false;
    await flushSave();
    historyOpen = true;
  };

  const docFindMatches = $derived(
    findOpen && findQuery ? findTextMatches(draftContent, findQuery, findCaseSensitive) : [],
  );

  const revealDocMatch = (index: number, matches = docFindMatches): void => {
    if (index < 0 || index >= matches.length) return;
    const target = matches[index];
    editorRef?.revealRange(target.from, target.to);
  };

  $effect(() => {
    // Re-run whenever page switches, document content edits, or search state updates.
    void activePageId;
    const open = findOpen;
    const matches = docFindMatches;
    if (!open || matches.length === 0) {
      if (untrack(() => findActiveIndex) !== -1) {
        findActiveIndex = -1;
      }
      editorRef?.setSearchHighlight([], -1);
      return;
    }
    const cur = untrack(() => findActiveIndex);
    const clamped = cur < 0 || cur >= matches.length ? 0 : cur;
    if (clamped !== cur) {
      findActiveIndex = clamped;
    }
    editorRef?.setSearchHighlight(matches, clamped);
  });

  const openDocFind = (): void => {
    if (!activePage) return;
    quickSwitchOpen = false;
    const selected = extractSelectionQuery(editorRef?.getSelectedText() ?? '');
    if (selected) {
      findQuery = selected;
    }
    findOpen = true;
    const nextMatches = findQuery ? findTextMatches(draftContent, findQuery, findCaseSensitive) : [];
    const nextIdx = findNearestMatchIndex(nextMatches, editorRef?.getCursorOffset() ?? 0);
    findActiveIndex = nextIdx;
    editorRef?.setSearchHighlight(nextMatches, nextIdx);
    if (nextIdx >= 0) {
      revealDocMatch(nextIdx, nextMatches);
    }
    void findBarRef?.focusAndSelect();
  };

  const handleDocFindQuery = (next: string): void => {
    findQuery = next;
    const nextMatches = next ? findTextMatches(draftContent, next, findCaseSensitive) : [];
    const nextIdx = findNearestMatchIndex(nextMatches, editorRef?.getCursorOffset() ?? 0);
    findActiveIndex = nextIdx;
    editorRef?.setSearchHighlight(nextMatches, nextIdx);
    if (nextIdx >= 0) {
      revealDocMatch(nextIdx, nextMatches);
    }
  };

  const toggleDocFindCase = (): void => {
    findCaseSensitive = !findCaseSensitive;
    const nextMatches = findQuery
      ? findTextMatches(draftContent, findQuery, findCaseSensitive)
      : [];
    const nextIdx = findNearestMatchIndex(nextMatches, editorRef?.getCursorOffset() ?? 0);
    findActiveIndex = nextIdx;
    editorRef?.setSearchHighlight(nextMatches, nextIdx);
    if (nextIdx >= 0) {
      revealDocMatch(nextIdx, nextMatches);
    }
  };

  const stepDocFind = (delta: 1 | -1): void => {
    if (docFindMatches.length === 0) return;
    const nextIdx = stepMatchIndex(findActiveIndex, docFindMatches.length, delta);
    findActiveIndex = nextIdx;
    editorRef?.setSearchHighlight(docFindMatches, nextIdx);
    revealDocMatch(nextIdx, docFindMatches);
  };

  const closeDocFind = (refocusEditor = true): void => {
    findOpen = false;
    findActiveIndex = -1;
    editorRef?.setSearchHighlight([], -1);
    if (refocusEditor) {
      requestAnimationFrame(() => editorRef?.focus());
    }
  };

  const handleRevisionRestored = (restoredPage: ProjectPage): void => {
    localHistoryRevision += 1;
    const exists = pages.some((p) => p.id === restoredPage.id);
    pages = (exists
      ? pages.map((p) => (p.id === restoredPage.id ? restoredPage : p))
      : [...pages, restoredPage]
    ).sort((a, b) => {
      if (a.isIndex !== b.isIndex) return a.isIndex ? -1 : 1;
      return a.title.localeCompare(b.title);
    });
    activePageId = restoredPage.id;
    draftTitle = restoredPage.title;
    draftContent = restoredPage.content;
    dirtyPageId = '';
    recordVisit(project.id, restoredPage.id);
    navHistory = pushPageHistory(navHistory, restoredPage.id);
  };

  const handleKeydown = (e: KeyboardEvent): void => {
    if (diagramOpen && !quickSwitchOpen) {
      if (document.querySelector('dialog[open]')) return;
      if (e.key === 'Escape') {
        e.preventDefault();
        diagramOpen = false;
        return;
      }
      if ((e.ctrlKey || e.metaKey) && ['h', 'f'].includes(e.key.toLowerCase())) return;
    }
    if ((e.ctrlKey || e.metaKey) && e.shiftKey && !e.altKey && e.key.toLowerCase() === 'h') {
      e.preventDefault();
      e.stopPropagation();
      if (historyOpen) {
        historyOpen = false;
      } else {
        void openDocHistory();
      }
      return;
    }
    if (historyOpen) return;
    if (e.key === 'Escape' && findOpen && !quickSwitchOpen) {
      e.preventDefault();
      e.stopPropagation();
      closeDocFind(true);
      return;
    }
    if (e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
      if (e.key === 'ArrowLeft') {
        e.preventDefault();
        e.stopPropagation();
        void navigateHistory('back');
        return;
      }
      if (e.key === 'ArrowRight') {
        e.preventDefault();
        e.stopPropagation();
        void navigateHistory('forward');
        return;
      }
      if (e.key === 'Home') {
        e.preventDefault();
        e.stopPropagation();
        quickSwitchOpen = false;
        void goHomePage();
        return;
      }
    }
    if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return;
    const key = e.key.toLowerCase();
    if (key === 'f') {
      if (quickSwitchOpen) return;
      e.preventDefault();
      e.stopPropagation();
      openDocFind();
    } else if (key === 'o') {
      e.preventDefault();
      e.stopPropagation();
      if (quickSwitchOpen) {
        closeQuickSwitch(true);
      } else {
        openQuickSwitch();
      }
    } else if (key === 'n') {
      e.preventDefault();
      e.stopPropagation();
      quickSwitchOpen = false;
      void createNewPage();
    } else if (key === 'b') {
      e.preventDefault();
      e.stopPropagation();
      filesOpen = !filesOpen;
    }
  };

  const preventNativeMouseNav = (e: MouseEvent): void => {
    if (e.button === 3 || e.button === 4) {
      e.preventDefault();
    }
  };

  const handleMouseNav = (e: MouseEvent): void => {
    if (e.button === 3) {
      e.preventDefault();
      void navigateHistory('back');
    } else if (e.button === 4) {
      e.preventDefault();
      void navigateHistory('forward');
    }
  };

  onMount(() => {
    window.addEventListener('keydown', handleKeydown, true);
    window.addEventListener('mousedown', preventNativeMouseNav, true);
    window.addEventListener('mouseup', handleMouseNav, true);
    return () => {
      window.removeEventListener('keydown', handleKeydown, true);
      window.removeEventListener('mousedown', preventNativeMouseNav, true);
      window.removeEventListener('mouseup', handleMouseNav, true);
    };
  });

  const handleDeletePage = async (e: MouseEvent, page: ProjectPage): Promise<void> => {
    e.stopPropagation();
    if (page.isIndex) return;
    loadSeq += 1;
    if (dirtyPageId === page.id) {
      dirtyPageId = '';
      if (saveTimer) {
        clearTimeout(saveTimer);
        saveTimer = undefined;
      }
    }
    try {
      await DeleteProjectPage(page.id);
      localHistoryRevision += 1;
      const remaining = pages.filter((p) => p.id !== page.id);
      pages = remaining;
      navHistory = prunePageHistory(navHistory, page.id);
      if (activePageId === page.id) {
        const next = remaining.find((p) => p.isIndex) ?? remaining[0] ?? null;
        if (next) {
          activePageId = next.id;
          recordVisit(project.id, next.id);
          draftTitle = next.title;
          draftContent = next.content;
          navHistory = pushPageHistory(navHistory, next.id);
        }
      }
    } catch (err) {
      console.error(err);
    }
  };
</script>

<main class="project-page">
  <div class="workspace">
    <aside
      class="files-rail"
      class:collapsed={!filesOpen}
      aria-label="Project pages"
    >
      <button
        type="button"
        class="rail-toggle"
        aria-expanded={filesOpen}
        title={filesOpen ? 'Collapse pages (Ctrl+B)' : 'Expand pages (Ctrl+B)'}
        onclick={() => (filesOpen = !filesOpen)}
      >
        <span class="rail-title">{project.name}</span>
        <span class="rail-count">[ {pages.length} ]</span>
        <svg
          class="rail-chevron"
          class:open={filesOpen}
          viewBox="0 0 12 12"
          fill="none"
          aria-hidden="true"
        >
          <path d="M2.5 4.25L6 7.75L9.5 4.25" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>

      {#if filesOpen}
        <nav class="page-list">
          {#each pages as p (p.id)}
            <div class="page-row" class:active={!diagramOpen && p.id === activePageId}>
              <button
                type="button"
                class="page-select"
                onclick={() => void selectPage(p)}
              >
                <span class="page-dot" aria-hidden="true"></span>
                <span class="page-item-title">{p.title}</span>
              </button>

              {#if !p.isIndex}
                <button
                  type="button"
                  class="page-delete"
                  aria-label={`Delete page ${p.title}`}
                  title="Delete page"
                  onclick={(e) => void handleDeletePage(e, p)}
                >
                  <svg viewBox="0 0 12 12" fill="none" aria-hidden="true">
                    <line class="groove" x1="2.5" y1="2.5" x2="9.5" y2="9.5" />
                    <line class="groove" x1="9.5" y1="2.5" x2="2.5" y2="9.5" />
                    <line class="leds" x1="2.5" y1="2.5" x2="9.5" y2="9.5" />
                    <line class="leds" x1="9.5" y1="2.5" x2="2.5" y2="9.5" />
                  </svg>
                </button>
              {/if}
            </div>
          {/each}
        </nav>
      {/if}
    </aside>

    <section class="editor-pane" class:diagram={diagramOpen}>
      {#if diagramOpen}
        {#key project.id}
          <ArchitectureDiagram projectId={project.id} onClose={() => (diagramOpen = false)} />
        {/key}
      {:else if activePage}
        <div class="doc-shell">
          <div class="doc-header">
            <div class="doc-nav" role="group" aria-label="Page history navigation">
              <button
                type="button"
                class="nav-arrow-btn"
                aria-label="Back to previous page"
                title="Back (Alt+←)"
                disabled={!canNavigateBack}
                onclick={() => void navigateHistory('back')}
              >
                <svg viewBox="0 0 14 14" fill="none" aria-hidden="true">
                  <path
                    d="M8.75 3.25L5 7l3.75 3.75"
                    stroke="currentColor"
                    stroke-width="1.5"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
              </button>
              <button
                type="button"
                class="nav-arrow-btn"
                aria-label="Forward to next page"
                title="Forward (Alt+→)"
                disabled={!canNavigateForward}
                onclick={() => void navigateHistory('forward')}
              >
                <svg viewBox="0 0 14 14" fill="none" aria-hidden="true">
                  <path
                    d="M5.25 3.25L9 7l-3.75 3.75"
                    stroke="currentColor"
                    stroke-width="1.5"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                  />
                </svg>
              </button>
            </div>
            <input
              bind:this={titleInputEl}
              type="text"
              class="doc-title"
              value={draftTitle}
              disabled={activePage.isIndex}
              aria-label="Page title"
              placeholder="Untitled"
              oninput={(e) => handleTitleInput((e.currentTarget as HTMLInputElement).value)}
              onkeydown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  void flushSave();
                  editorRef?.focus();
                }
              }}
              onblur={() => void flushSave()}
            />
            <button
              class="diagram-toggle"
              title="Open the project architecture diagram"
              onclick={() => {
                closeDocFind(false);
                void flushSave();
                diagramOpen = true;
              }}
            >
              <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" aria-hidden="true">
                <path d="M8 6v3H3v2m5-2h5v2" />
                <rect x="5" y="1" width="6" height="5" rx="1" />
                <rect x="1" y="11" width="4" height="4" rx="1" />
                <rect x="11" y="11" width="4" height="4" rx="1" />
              </svg>
              Architecture
            </button>
            <IconButton
              icon="history"
              label="Open documentation edit history (Ctrl+Shift+H)"
              onclick={() => void openDocHistory()}
            />
          </div>

          <div class="doc-editor-stage">
            <FindBar
              bind:this={findBarRef}
              open={findOpen}
              query={findQuery}
              caseSensitive={findCaseSensitive}
              matchCount={docFindMatches.length}
              activeIndex={findActiveIndex}
              placeholder="Find in document…"
              ariaLabel="Find in documentation page"
              onQueryChange={handleDocFindQuery}
              onToggleCaseSensitive={toggleDocFindCase}
              onPrev={() => stepDocFind(-1)}
              onNext={() => stepDocFind(1)}
              onClose={() => closeDocFind(true)}
            />
            <MarkdownLiveEditor
              bind:this={editorRef}
              projectId={project.id}
              pageId={activePage.id}
              value={draftContent}
              {pages}
              onChange={handleContentChange}
              onOpenWikiLink={handleEditorOpenWikiLink}
              onSaveShortcut={handleEditorSaveShortcut}
            />
          </div>
        </div>
      {:else if loading}
        <div class="loading-state">Loading knowledge base…</div>
      {/if}
    </section>
  </div>

  {#if quickSwitchOpen}
    <div
      class="qs-backdrop"
      role="presentation"
      onclick={(e) => {
        if (e.target === e.currentTarget) closeQuickSwitch(true);
      }}
    >
      <div class="qs-modal" role="dialog" aria-modal="true" aria-label="Quick switch page">
        <div class="qs-input-wrap">
          <svg class="qs-search-icon" viewBox="0 0 14 14" fill="none" aria-hidden="true">
            <circle cx="6.25" cy="6.25" r="4.25" stroke="currentColor" stroke-width="1.35" />
            <line x1="9.4" y1="9.4" x2="12.5" y2="12.5" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
          </svg>
          <input
            bind:this={quickSwitchInputEl}
            type="text"
            class="qs-input"
            placeholder="Find or create a page..."
            aria-label="Find or create a page"
            value={quickSwitchQuery}
            oninput={(e) => {
              quickSwitchQuery = (e.currentTarget as HTMLInputElement).value;
              quickSwitchIndex = 0;
            }}
            onkeydown={handleQuickSwitchKeydown}
          />
        </div>

        <div class="qs-section-label">
          {quickSwitchQuery.trim() ? 'MATCHING PAGES' : 'RECENTLY VISITED'}
        </div>

        <div class="qs-list" role="listbox">
          {#each quickSwitchResults as item, idx (item.id)}
            <button
              type="button"
              class="qs-item"
              class:highlighted={idx === quickSwitchIndex}
              role="option"
              aria-selected={idx === quickSwitchIndex}
              onmouseenter={() => (quickSwitchIndex = idx)}
              onclick={() => void commitQuickSwitchSelection(idx)}
            >
              <span class="qs-item-title">{item.title}</span>
              {#if item.id === activePageId}
                <span class="qs-tag">CURRENT</span>
              {:else if item.isIndex}
                <span class="qs-tag">HOME</span>
              {/if}
            </button>
          {/each}

          {#if quickSwitchCanCreate}
            {@const createIdx = quickSwitchResults.length}
            <button
              type="button"
              class="qs-item qs-create"
              class:highlighted={createIdx === quickSwitchIndex}
              role="option"
              aria-selected={createIdx === quickSwitchIndex}
              onmouseenter={() => (quickSwitchIndex = createIdx)}
              onclick={() => void commitQuickSwitchSelection(createIdx)}
            >
              <span class="qs-item-title">Create "{quickSwitchQuery.trim()}"</span>
              <span class="qs-tag">NEW</span>
            </button>
          {/if}

          {#if quickSwitchResults.length === 0 && !quickSwitchCanCreate}
            <p class="qs-empty">No pages found</p>
          {/if}
        </div>
      </div>
    </div>
  {/if}
  <DocHistoryDrawer
    open={historyOpen}
    projectId={project.id}
    projectName={project.name}
    activePageId={activePage?.id ?? ''}
    activePageTitle={activePage?.title ?? ''}
    revisionSignal={pagesRevision + localHistoryRevision}
    onRestored={handleRevisionRestored}
    onClose={() => (historyOpen = false)}
  />
</main>

<style>
  .project-page {
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    flex-direction: column;
    overflow: hidden;
  }

  .workspace {
    position: relative;
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    overflow: hidden;
  }

  /* Cohesive carved-metal collapsible rail matching Home's .refs-rail, ChatHistoryPanel, and Kanban columns. */
  .files-rail {
    flex: 0 0 auto;
    align-self: flex-start;
    width: 224px;
    max-height: calc(100% - 28px);
    margin: 14px 0 14px 16px;
    display: flex;
    flex-direction: column;
    border-radius: 12px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 2px 5px rgba(0, 0, 0, 0.55),
      0 1px 0 rgba(255, 255, 255, 0.08);
    overflow: hidden;
    transition: width 180ms cubic-bezier(0.22, 1, 0.36, 1);
  }

  .files-rail.collapsed {
    width: auto;
  }

  .rail-toggle {
    flex: 0 0 auto;
    width: 100%;
    padding: 10px 12px;
    border: none;
    background: transparent;
    background-image: radial-gradient(circle 0.7px at 50% 50%, rgba(255, 255, 255, 0.08) 100%, transparent 100%);
    background-size: 7px 7px;
    display: flex;
    align-items: center;
    gap: 7px;
    cursor: pointer;
    user-select: none;
    color: #d4d4d8;
    transition: color 140ms ease;
  }

  .rail-toggle:hover {
    color: #f4f4f5;
  }

  .rail-toggle:focus-visible {
    outline: 1px solid rgba(255, 255, 255, 0.22);
    outline-offset: -2px;
  }

  .rail-title {
    font-size: 10.5px;
    font-weight: 700;
    letter-spacing: 0.12em;
    text-transform: uppercase;
    color: inherit;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    max-width: 132px;
  }

  .rail-count {
    flex: 0 0 auto;
    font-size: 10px;
    letter-spacing: 0.08em;
    font-variant-numeric: tabular-nums;
    color: #52525b;
    white-space: nowrap;
  }

  .rail-chevron {
    margin-left: auto;
    width: 11px;
    height: 11px;
    flex: 0 0 auto;
    color: #52525b;
    transform: rotate(-90deg);
    transition: transform 180ms cubic-bezier(0.22, 1, 0.36, 1), color 140ms ease;
  }

  .rail-chevron.open {
    transform: rotate(0deg);
  }

  .rail-toggle:hover .rail-chevron {
    color: #a1a1aa;
  }

  .page-list {
    flex: 1 1 auto;
    min-height: 0;
    overflow-y: auto;
    padding: 8px 10px 10px;
    border-top: 1px solid rgba(255, 255, 255, 0.06);
    display: flex;
    flex-direction: column;
    gap: 3px;
  }

  .page-list::-webkit-scrollbar {
    width: 5px;
  }

  .page-list::-webkit-scrollbar-track {
    background: transparent;
  }

  .page-list::-webkit-scrollbar-thumb {
    background: #27272a;
    border-radius: 3px;
  }

  .page-row {
    flex: 0 0 auto;
    width: 100%;
    height: 28px;
    padding: 0 6px;
    border-radius: 7px;
    border: 1px solid transparent;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
    transition: background 140ms ease, border-color 140ms ease;
  }

  .page-row:hover {
    background: rgba(255, 255, 255, 0.03);
  }

  .page-row.active {
    background: #18181b;
    border-color: rgba(255, 255, 255, 0.09);
  }

  .page-select {
    flex: 1 1 auto;
    min-width: 0;
    padding: 2px 0;
    border: none;
    background: transparent;
    display: flex;
    align-items: center;
    gap: 8px;
    text-align: left;
    color: #a1a1aa;
    font-size: 12.5px;
    cursor: pointer;
    transition: color 140ms ease, text-shadow 140ms ease;
  }

  .page-row:hover .page-select {
    color: #e4e4e7;
  }

  .page-row.active .page-select {
    color: #f4f4f5;
    font-weight: 500;
    text-shadow: 0 0 6px rgba(244, 244, 245, 0.22);
  }

  .page-dot {
    width: 5px;
    height: 5px;
    flex: 0 0 auto;
    border-radius: 50%;
    background: #3f3f46;
    transition: background 160ms ease, box-shadow 160ms ease;
  }

  .page-row:hover .page-dot {
    background: #71717a;
  }

  .page-row.active .page-dot {
    background: #f4f4f5;
    box-shadow: 0 0 6px rgba(244, 244, 245, 0.75);
  }

  .page-item-title {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }

  .page-delete {
    flex: 0 0 auto;
    width: 18px;
    height: 18px;
    padding: 0;
    border: none;
    border-radius: 4px;
    background: transparent;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    opacity: 0;
    transition: opacity 140ms ease;
  }

  .page-delete svg {
    width: 10px;
    height: 10px;
    overflow: visible;
  }

  .page-delete .groove {
    stroke: #52525b;
    stroke-width: 1.4;
    stroke-linecap: round;
    transition: stroke 140ms ease, opacity 140ms ease;
  }

  .page-delete .leds {
    stroke: #f87171;
    stroke-width: 1.5;
    stroke-linecap: round;
    stroke-dasharray: 0.01 2.4;
    opacity: 0;
    transition: opacity 140ms ease, filter 140ms ease;
  }

  .page-row:is(:hover, :focus-within) .page-delete {
    opacity: 1;
  }

  .page-delete:is(:hover, :focus-visible) .groove {
    stroke: #f87171;
    opacity: 0.45;
  }

  .page-delete:is(:hover, :focus-visible) .leds {
    opacity: 1;
    filter: drop-shadow(0 0 3px rgba(248, 113, 113, 0.85));
  }

  .editor-pane {
    flex: 1 1 auto;
    min-width: 0;
    min-height: 0;
    display: flex;
    justify-content: center;
    padding: 24px clamp(20px, 5vw, 64px) 0;
    overflow: hidden;
  }

  .editor-pane.diagram {
    padding: 14px 16px;
  }

  .diagram-toggle {
    display: inline-flex;
    align-items: center;
    gap: 7px;
    padding: 6px 10px;
    border: 1px solid #3f3f46;
    border-radius: 7px;
    background: #232327;
    color: #d4d4d8;
    font-size: 12px;
    cursor: pointer;
  }

  .diagram-toggle:hover { background: #303036; color: white; }

  .doc-shell {
    width: min(840px, 100%);
    min-height: 0;
    display: flex;
    flex-direction: column;
    gap: 10px;
  }

  .doc-editor-stage {
    position: relative;
    flex: 1 1 auto;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }

  .doc-header {
    flex: 0 0 auto;
    display: flex;
    align-items: center;
    gap: 10px;
    padding-bottom: 12px;
    border-bottom: 1px solid rgba(255, 255, 255, 0.07);
  }

  .doc-nav {
    flex: 0 0 auto;
    display: inline-flex;
    align-items: center;
    gap: 4px;
  }

  .nav-arrow-btn {
    width: 28px;
    height: 28px;
    padding: 0;
    border-radius: 7px;
    background: #141417;
    border: 1px solid #09090b;
    box-shadow:
      inset 0 1px 3px rgba(0, 0, 0, 0.5),
      0 1px 0 rgba(255, 255, 255, 0.06);
    color: #a1a1aa;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    cursor: pointer;
    transition:
      color 140ms ease,
      border-color 140ms ease,
      background-color 140ms ease,
      opacity 140ms ease;
  }

  .nav-arrow-btn svg {
    width: 14px;
    height: 14px;
  }

  .nav-arrow-btn:hover:not(:disabled) {
    color: #f4f4f5;
    background: #1b1b20;
    border-color: rgba(255, 255, 255, 0.14);
  }

  .nav-arrow-btn:active:not(:disabled) {
    transform: translateY(0.5px);
  }

  .nav-arrow-btn:disabled {
    opacity: 0.3;
    cursor: default;
  }

  .doc-title {
    flex: 1 1 auto;
    min-width: 0;
    width: 100%;
    padding: 0 4px;
    border: none;
    background: transparent;
    color: #fafafa;
    font-size: 30px;
    font-weight: 650;
    letter-spacing: -0.025em;
    line-height: 1.2;
    outline: none;
  }

  .doc-title:disabled {
    color: #fafafa;
    cursor: default;
  }

  .loading-state {
    margin: auto;
    color: #71717a;
    font-size: 13px;
  }

  /* Quick Switcher (Ctrl+O) */
  .qs-backdrop {
    position: fixed;
    inset: 0;
    z-index: 40;
    display: flex;
    align-items: flex-start;
    justify-content: center;
    padding: 14vh 20px 20px;
    background: rgba(9, 9, 11, 0.65);
    backdrop-filter: blur(4px);
  }

  .qs-modal {
    width: min(500px, 100%);
    border-radius: 14px;
    background: #141417;
    border: 1px solid rgba(255, 255, 255, 0.12);
    box-shadow:
      0 24px 60px rgba(0, 0, 0, 0.72),
      inset 0 1px 0 rgba(255, 255, 255, 0.06);
    overflow: hidden;
    display: flex;
    flex-direction: column;
  }

  .qs-input-wrap {
    position: relative;
    display: flex;
    align-items: center;
    border-bottom: 1px solid rgba(255, 255, 255, 0.07);
  }

  .qs-search-icon {
    position: absolute;
    left: 16px;
    width: 14px;
    height: 14px;
    color: #71717a;
    pointer-events: none;
  }

  .qs-input {
    width: 100%;
    height: 46px;
    padding: 0 16px 0 40px;
    border: none;
    background: transparent;
    color: #fafafa;
    font-size: 14.5px;
    outline: none;
  }

  .qs-input::placeholder {
    color: #52525b;
  }

  .qs-section-label {
    padding: 9px 14px 4px;
    font-size: 9.5px;
    font-weight: 600;
    letter-spacing: 0.14em;
    color: #71717a;
    user-select: none;
  }

  .qs-list {
    max-height: 300px;
    overflow-y: auto;
    padding: 4px 8px 8px;
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .qs-item {
    width: 100%;
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 10px;
    padding: 9px 10px;
    border: none;
    border-radius: 8px;
    background: transparent;
    color: #d4d4d8;
    font-size: 13.5px;
    text-align: left;
    cursor: pointer;
    transition: background 100ms ease, color 100ms ease;
  }

  .qs-item.highlighted {
    background: #18181b;
    color: #f4f4f5;
    box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.09);
  }

  .qs-item-title {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }

  .qs-create .qs-item-title {
    color: #e4e4e7;
  }

  .qs-tag {
    flex: 0 0 auto;
    font-size: 9px;
    font-weight: 600;
    letter-spacing: 0.1em;
    color: #71717a;
    padding: 1px 6px;
    border-radius: 4px;
    border: 1px solid rgba(255, 255, 255, 0.08);
  }

  .qs-empty {
    margin: 14px 8px;
    text-align: center;
    font-size: 12px;
    color: #52525b;
  }
</style>
