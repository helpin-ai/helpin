import { describe, expect, it } from 'vitest';
import type { ClientRect, DroppableContainer } from '@dnd-kit/core';
import { createPMBoardCollisionDetection } from '../KanbanBoard.dnd';

function rect(left: number, top: number, width: number, height: number): ClientRect {
  return { left, top, width, height, right: left + width, bottom: top + height };
}

function makeContainer(id: string, box: ClientRect): DroppableContainer {
  return {
    id,
    key: id,
    disabled: false,
    node: { current: null },
    rect: { current: box },
    data: { current: {} },
  };
}

describe('createPMBoardCollisionDetection', () => {
  it('picks an empty tall swimlane cell under the pointer instead of an adjacent card in States + Group By mode', () => {
    const detect = createPMBoardCollisionDetection({ gridLayout: true, columnsMode: 'state' });
    const backlogCard = makeContainer('lane-0::task-1', rect(0, 140, 320, 96));
    const todoCard = makeContainer('lane-0::task-2', rect(330, 140, 320, 96));
    const emptyInProgressCell = makeContainer('grid:lane-0|state-in-progress', rect(660, 140, 330, 1415));
    const lane1InProgressCell = makeContainer('grid:lane-1|state-in-progress', rect(660, 1580, 330, 72));

    const containers = [backlogCard, todoCard, emptyInProgressCell, lane1InProgressCell];
    const droppableRects = new Map(containers.map((c) => [c.id, c.rect.current!]));

    const hits = detect({
      active: {
        id: 'lane-0::task-1',
        data: { current: {} },
        rect: { current: { initial: rect(0, 140, 320, 96), translated: rect(680, 160, 320, 96) } },
      },
      collisionRect: rect(680, 160, 320, 96),
      droppableRects,
      droppableContainers: containers,
      pointerCoordinates: { x: 800, y: 200 },
    });

    expect(hits[0]?.id).toBe('grid:lane-0|state-in-progress');
  });

  it('prioritizes the grid cell droppable when hovering over a card in another swimlane group', () => {
    const detect = createPMBoardCollisionDetection({ gridLayout: true, columnsMode: 'state' });
    const lane0Card = makeContainer('lane-0::task-9', rect(330, 1280, 320, 96));
    const lane0Cell = makeContainer('grid:lane-0|state-todo', rect(330, 140, 330, 1415));
    const lane1Cell = makeContainer('grid:lane-1|state-todo', rect(330, 1580, 330, 72));

    const containers = [lane0Card, lane0Cell, lane1Cell];
    const droppableRects = new Map(containers.map((c) => [c.id, c.rect.current!]));

    const hits = detect({
      active: {
        id: 'lane-1::task-2',
        data: { current: {} },
        rect: { current: { initial: rect(330, 1585, 320, 60), translated: rect(335, 1300, 320, 60) } },
      },
      collisionRect: rect(335, 1300, 320, 60),
      droppableRects,
      droppableContainers: containers,
      pointerCoordinates: { x: 450, y: 1320 },
    });

    expect(hits[0]?.id).toBe('grid:lane-0|state-todo');
  });

  it('targets state-drop blocks directly under the pointer in ungrouped Categories mode', () => {
    const detect = createPMBoardCollisionDetection({ gridLayout: false, columnsMode: 'state_type' });
    const card = makeContainer('task-1', rect(0, 100, 320, 96));
    const stateA = makeContainer('state-drop:state-a', rect(340, 80, 320, 100));
    const stateB = makeContainer('state-drop:state-b', rect(340, 190, 320, 100));

    const containers = [card, stateA, stateB];
    const droppableRects = new Map(containers.map((c) => [c.id, c.rect.current!]));

    const hits = detect({
      active: {
        id: 'task-1',
        data: { current: {} },
        rect: { current: { initial: rect(0, 100, 320, 96), translated: rect(350, 200, 320, 96) } },
      },
      collisionRect: rect(350, 200, 320, 96),
      droppableRects,
      droppableContainers: containers,
      pointerCoordinates: { x: 450, y: 230 },
    });

    expect(hits[0]?.id).toBe('state-drop:state-b');
  });
});
