import { setupWorker } from 'msw/browser';
import { authAndProjectHandlers } from './handlers/authAndProjects';
import { literatureAndNotesHandlers } from './handlers/literatureAndNotes';
import { mentorAndRouterHandlers } from './handlers/mentorAndRouter';
import { planningAndExecHandlers } from './handlers/planningAndExec';
import { qaHandlers } from './handlers/qa';

export const handlers = [
  ...authAndProjectHandlers,
  ...literatureAndNotesHandlers,
  ...planningAndExecHandlers,
  ...mentorAndRouterHandlers,
  ...qaHandlers,
];

export const worker = setupWorker(...handlers);
