import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { listAIModels } from '@/services/api/ai';
import { qk } from '@/services/queryKeys';

export function useAIModelSelection() {
  const [selectedModel, setSelectedModel] = useState('');
  const { data, isPending, isError } = useQuery({
    queryKey: qk.aiModels(),
    queryFn: listAIModels,
  });

  const availableModels = data ?? [];
  // Backend transport and model execution are separate: the local Go API
  // intentionally exposes simulated models without needing provider keys.
  const requireLiveModels = import.meta.env.VITE_AI_REQUIRE_LIVE === 'true'
    || (import.meta.env.PROD && import.meta.env.MODE !== 'integration');
  const models = requireLiveModels
    ? availableModels.filter((model) => model.mode === 'live')
    : availableModels;
  const activeModel = models.find((model) => model.id === selectedModel)
    ?? models.find((model) => model.is_default)
    ?? models[0];

  let modelStatus = '';
  if (!activeModel) {
    if (isPending) modelStatus = '正在加载模型…';
    else if (isError) modelStatus = '加载模型失败';
    else modelStatus = '暂无可用模型';
  }

  return { models, activeModel, setSelectedModel, modelStatus };
}
