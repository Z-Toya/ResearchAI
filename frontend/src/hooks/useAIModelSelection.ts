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
  const models = import.meta.env.VITE_API_MODE === 'real'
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
