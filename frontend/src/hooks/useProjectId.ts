import { useEffect, useRef } from 'react';
import { useParams } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { useUiStore } from '@/stores/useUiStore';

const activeAbortControllers = new Set<AbortController>();

export function registerQaAbortController(controller: AbortController): () => void {
  activeAbortControllers.add(controller);
  return () => {
    activeAbortControllers.delete(controller);
  };
}

export function abortAllActiveQaStreams(): void {
  for (const controller of activeAbortControllers) {
    controller.abort();
  }
  activeAbortControllers.clear();
}

export function useProjectId(): string {
  const { projectId } = useParams<{ projectId?: string }>();
  const currentProjectId = projectId || 'proj-a';
  const queryClient = useQueryClient();
  const prevProjectIdRef = useRef<string | null>(null);
  const closeQuickQa = useUiStore((s) => s.closeQuickQa);
  const setLastProjectId = useUiStore((s) => s.setLastProjectId);
  const setRagDegraded = useUiStore((s) => s.setRagDegraded);

  useEffect(() => {
    setLastProjectId(currentProjectId);

    if (prevProjectIdRef.current && prevProjectIdRef.current !== currentProjectId) {
      abortAllActiveQaStreams();
      void queryClient.cancelQueries({
        predicate: (q) => q.queryKey[0] === 'p' && q.queryKey[1] !== currentProjectId,
      });
      closeQuickQa();
      setRagDegraded(false);
    }

    prevProjectIdRef.current = currentProjectId;
  }, [currentProjectId, queryClient, closeQuickQa, setLastProjectId, setRagDegraded]);

  return currentProjectId;
}
