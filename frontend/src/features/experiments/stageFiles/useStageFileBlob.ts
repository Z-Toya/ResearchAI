import { useQuery } from '@tanstack/react-query';
import { downloadStageFile } from '@/services/api/schedule';
import { qk } from '@/services/queryKeys';

// Shares one cache entry per file with the archive list (same key prefix), so opening a
// preview after a thumbnail or a download does not fetch the bytes twice.
export function useStageFileBlob(
  projectId: string,
  stageId: string,
  fileId: string,
  enabled = true,
) {
  return useQuery({
    queryKey: [...qk.stageFiles(projectId, stageId), 'blob', fileId],
    queryFn: ({ signal }) => downloadStageFile(projectId, stageId, fileId, signal),
    enabled,
    staleTime: Number.POSITIVE_INFINITY,
  });
}
