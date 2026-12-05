import { describe, expect, it } from 'vitest';
import { qk } from '@/services/queryKeys';

describe('queryKeys factory', () => {
  it('namespaces every project-scoped key with ["p", projectId, ...]', () => {
    const keysA = [
      qk.projectOverview('proj-a'),
      qk.papers('proj-a'),
      qk.paperDetail('proj-a', 'pA'),
      qk.paperPages('proj-a', 'pA', 'single-4'),
      qk.annotations('proj-a'),
      qk.annotationsPrefix('proj-a'),
      qk.notes('proj-a'),
      qk.noteDetailPrefix('proj-a'),
      qk.planningConfig('proj-a'),
      qk.candidates('proj-a', 'job'),
      qk.candidatesPrefix('proj-a'),
      qk.schedule('proj-a'),
      qk.experiments('proj-a'),
      qk.experimentDetailPrefix('proj-a'),
      qk.reports('proj-a'),
      qk.recommendations('proj-a'),
      qk.qaSessions('proj-a'),
      qk.qaMessages('proj-a', 'qs-1'),
    ];

    for (const k of keysA) {
      expect(k[0]).toBe('p');
      expect(k[1]).toBe('proj-a');
    }

    expect(qk.papers('proj-a')).not.toEqual(qk.papers('proj-b'));
  });
});
