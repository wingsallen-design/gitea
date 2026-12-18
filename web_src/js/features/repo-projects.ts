import {contrastColor} from '../utils/color.ts';
import {createSortable} from '../modules/sortable.ts';
import {POST} from '../modules/fetch.ts';
import {performFetchActionRequest} from '../modules/fetch-action.ts';
import {hideModal} from '../modules/modal.ts';
import {queryElemChildren, queryElems, toggleElem} from '../utils/dom.ts';
import type {SortableEvent} from 'sortablejs';
import {toggleFullScreen} from '../utils.ts';
import {registerGlobalInitFunc} from '../modules/observer.ts';
import {localUserSettings} from '../modules/user-settings.ts';

function updateIssueCount(card: HTMLElement): void {
  const parent = card.parentElement!;
  const count = parent.querySelectorAll('.issue-card').length;
  parent.querySelector('.project-column-issue-count')!.textContent = String(count);
}

function sortCards(cardList: HTMLElement): void {
  const sortMode = cardList.closest<HTMLElement>('.project-column')!.getAttribute('data-sort-mode')!;
  if (sortMode === 'manual') return;

  const cards = Array.from(cardList.querySelectorAll<HTMLElement>(':scope > .issue-card'));
  const value = (card: HTMLElement, name: string) => Number(card.getAttribute(`data-${name}`));

  cards.sort((a, b) => {
    switch (sortMode) {
      case 'newest_first':
        return value(b, 'created') - value(a, 'created') || value(b, 'issue') - value(a, 'issue');
      case 'oldest_first':
        return value(a, 'created') - value(b, 'created') || value(a, 'issue') - value(b, 'issue');
      case 'recently_updated':
        return value(b, 'updated') - value(a, 'updated') ||
          value(b, 'created') - value(a, 'created') ||
          value(b, 'issue') - value(a, 'issue');
      case 'recently_closed': {
        const aClosed = a.getAttribute('data-is-closed') === 'true';
        const bClosed = b.getAttribute('data-is-closed') === 'true';
        const closedOrder = Number(bClosed) - Number(aClosed);
        if (closedOrder) return closedOrder;
        if (aClosed) {
          const closeOrder = value(b, 'closed') - value(a, 'closed');
          if (closeOrder) return closeOrder;
        }
        return value(b, 'created') - value(a, 'created') || value(b, 'issue') - value(a, 'issue');
      }
      case 'issue_number_ascending':
        return value(a, 'index') - value(b, 'index') || value(a, 'issue') - value(b, 'issue');
      case 'issue_number_descending':
        return value(b, 'index') - value(a, 'index') || value(b, 'issue') - value(a, 'issue');
      default:
        return value(b, 'issue') - value(a, 'issue');
    }
  });

  cardList.append(...cards);
}

async function moveIssue({item, from, to, oldIndex}: SortableEvent): Promise<void> {
  updateIssueCount(from);
  updateIssueCount(to);

  const prevCard = item.previousElementSibling;
  const resp = await performFetchActionRequest(item, {
    method: 'POST',
    url: `${to.getAttribute('data-url')}/move`,
    data: {
      issueID: parseInt(item.getAttribute('data-issue')!),
      prevIssueID: prevCard ? parseInt(prevCard.getAttribute('data-issue')!) : 0,
    },
  });
  if (resp) sortCards(to);
  // disable sortable for non manual?
  if (!resp && oldIndex !== undefined) from.insertBefore(item, from.children[oldIndex]);
}

function initRepoProjectSortable(): void {
  // the HTML layout is: #project-board.board > .project-column .cards > .issue-card
  const mainBoard = document.querySelector<HTMLElement>('#project-board')!;
  let boardColumns = mainBoard.querySelectorAll<HTMLElement>('.project-column');
  createSortable(mainBoard, {
    group: 'project-column',
    draggable: '.project-column',
    handle: '.project-column-header',
    delayOnTouchOnly: true,
    delay: 500,
    onSort: async () => {
      boardColumns = mainBoard.querySelectorAll<HTMLElement>('.project-column');

      const columnSorting = {
        columns: Array.from(boardColumns, (column, i) => ({
          columnID: parseInt(column.getAttribute('data-id')!),
          sorting: i,
        })),
      };

      try {
        await POST(mainBoard.getAttribute('data-url')!, {
          data: columnSorting,
        });
      } catch (error) {
        console.error(error);
      }
    },
  });

  for (const boardColumn of boardColumns) {
    const boardCardList = boardColumn.querySelector<HTMLElement>('.cards')!;
    createSortable(boardCardList, {
      group: 'shared',
      onAdd: moveIssue,
      onUpdate: moveIssue,
      onMove: (event) => {
        if (event.from !== event.to) return true;
        return event.from.closest<HTMLElement>('.project-column')!.getAttribute('data-sort-mode') === 'manual';
      },
      delayOnTouchOnly: true,
      delay: 500,
    });
  }

  queryElems(mainBoard, '.project-column-sort-mode', (button) => {
    button.addEventListener('click', async () => {
      const resp = await performFetchActionRequest(button, {
        url: button.getAttribute('data-url')!,
        method: 'POST',
      });
      if (resp) window.location.reload();
    });
  });
}

function initRepoProjectColumnEdit(writableProjectBoard: Element): void {
  const elModal = document.querySelector<HTMLDialogElement>('#project-column-modal-edit')!;
  const elForm = elModal.querySelector<HTMLFormElement>('form')!;

  const elColumnId = elForm.querySelector<HTMLInputElement>('input[name="id"]')!;
  const elColumnTitle = elForm.querySelector<HTMLInputElement>('input[name="title"]')!;
  const elColumnColor = elForm.querySelector<HTMLInputElement>('input[name="color"]')!;

  const attrDataColumnId = 'data-modal-project-column-id';
  const attrDataColumnTitle = 'data-modal-project-column-title-input';
  const attrDataColumnColor = 'data-modal-project-column-color-input';

  // the "new" button is not in project board, so need to query from document
  queryElems(document, '.show-project-column-modal-edit', (el) => {
    el.addEventListener('click', () => {
      elColumnId.value = el.getAttribute(attrDataColumnId)!;
      elColumnTitle.value = el.getAttribute(attrDataColumnTitle)!;
      elColumnColor.value = el.getAttribute(attrDataColumnColor)!;
      elColumnColor.dispatchEvent(new Event('input', {bubbles: true})); // trigger the color picker
    });
  });

  elForm.addEventListener('submit', async (e) => {
    e.preventDefault();
    const columnId = elColumnId.value;
    const actionBaseLink = elForm.getAttribute('data-action-base-link');

    const formData = new FormData(elForm);
    const formLink = columnId ? `${actionBaseLink}/${columnId}` : `${actionBaseLink}/columns/new`;
    const formMethod = columnId ? 'PUT' : 'POST';

    try {
      elForm.classList.add('is-loading');
      const resp = await performFetchActionRequest(elForm, {url: formLink, method: formMethod, data: formData});
      if (!resp) return;
      if (!columnId) {
        window.location.reload(); // newly added column, need to reload the page
        return;
      }

      // update the newly saved column title and color in the project board (to avoid reload)
      const elEditButton = writableProjectBoard.querySelector<HTMLButtonElement>(`.show-project-column-modal-edit[${CSS.escape(attrDataColumnId)}="${CSS.escape(columnId)}"]`)!;
      elEditButton.setAttribute(attrDataColumnTitle, elColumnTitle.value);
      elEditButton.setAttribute(attrDataColumnColor, elColumnColor.value);

      const elBoardColumn = writableProjectBoard.querySelector<HTMLElement>(`.project-column[data-id="${CSS.escape(columnId)}"]`)!;
      const elBoardColumnTitle = elBoardColumn.querySelector<HTMLElement>(`.project-column-title-text`)!;
      elBoardColumnTitle.textContent = elColumnTitle.value;
      if (elColumnColor.value) {
        const textColor = contrastColor(elColumnColor.value);
        elBoardColumn.style.setProperty('background', elColumnColor.value, 'important');
        elBoardColumn.style.setProperty('color', textColor, 'important');
        queryElemChildren(elBoardColumn, '.divider', (divider: HTMLElement) => divider.style.color = textColor);
      } else {
        elBoardColumn.style.removeProperty('background');
        elBoardColumn.style.removeProperty('color');
        queryElemChildren(elBoardColumn, '.divider', (divider: HTMLElement) => divider.style.removeProperty('color'));
      }

      hideModal(elModal);
    } finally {
      elForm.classList.remove('is-loading');
    }
  });
}

function initRepoProjectToggleFullScreen(elProjectsView: HTMLElement): void {
  const enterFullscreenBtn = document.querySelector('.screen-full');
  const exitFullscreenBtn = document.querySelector('.screen-normal');
  if (!enterFullscreenBtn || !exitFullscreenBtn) return;

  const settingKey = 'projects-view-options';
  type ProjectsViewOptions = {
    fullScreen: boolean;
  };
  const opts = localUserSettings.getJsonObject<ProjectsViewOptions>(settingKey, {fullScreen: false});
  const toggleFullscreenState = (isFullScreen: boolean) => {
    toggleFullScreen(elProjectsView, isFullScreen);
    toggleElem(enterFullscreenBtn, !isFullScreen);
    toggleElem(exitFullscreenBtn, isFullScreen);

    opts.fullScreen = isFullScreen;
    localUserSettings.setJsonObject(settingKey, opts);
  };

  enterFullscreenBtn.addEventListener('click', () => toggleFullscreenState(true));
  exitFullscreenBtn.addEventListener('click', () => toggleFullscreenState(false));
  if (opts.fullScreen) {
    // a temporary solution to remember the full screen state, not perfect,
    // just make UX better than before, especially for users who need to change the label filter frequently and want to keep full screen mode.
    toggleFullscreenState(true);
  }
}

export function initRepoProjectsView(): void {
  registerGlobalInitFunc('initRepoProjectsView', (elProjectsView) => {
    initRepoProjectToggleFullScreen(elProjectsView);

    const writableProjectBoard = document.querySelector('#project-board[data-project-board-writable="true"]');
    if (!writableProjectBoard) return;

    initRepoProjectSortable();
    initRepoProjectColumnEdit(writableProjectBoard);
  });
}
