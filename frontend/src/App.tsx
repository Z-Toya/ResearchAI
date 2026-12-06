import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useEffect } from 'react';
import { BrowserRouter, Navigate, Route, Routes, useNavigate } from 'react-router-dom';
import { AppShell } from '@/components/layout/AppShell';
import { ToastViewport } from '@/components/common/ToastViewport';
import { TooltipProvider } from '@/components/ui/Tooltip';
import { LoginPage } from '@/features/auth/LoginPage';
import { ExperimentArchivesPage } from '@/features/experiments/ExperimentArchivesPage';
import { ExperimentSchedulePage } from '@/features/experiments/ExperimentSchedulePage';
import { ExperimentsLayout } from '@/features/experiments/ExperimentsLayout';
import { StageFileArchivesPage } from '@/features/experiments/StageFileArchivesPage';
import { StageReportPage } from '@/features/experiments/StageReportPage';
import { LiteratureLayout } from '@/features/literature/LiteratureLayout';
import { LiteratureListPage } from '@/features/literature/LiteratureListPage';
import { PaperComparePage } from '@/features/literature/PaperComparePage';
import { PaperReaderPage } from '@/features/literature/PaperReaderPage';
import { MentorGuidancePage } from '@/features/mentor/MentorGuidancePage';
import { MentorInspectPage } from '@/features/mentor/MentorInspectPage';
import { MentorOverviewPage } from '@/features/mentor/MentorOverviewPage';
import { RouterMetricsPage } from '@/features/model-router/RouterMetricsPage';
import { RouterPipelinePage } from '@/features/model-router/RouterPipelinePage';
import { NotesPage } from '@/features/notes/NotesPage';
import { PlanningCandidatesPage } from '@/features/planning/PlanningCandidatesPage';
import { PlanningConditionsPage } from '@/features/planning/PlanningConditionsPage';
import { PlanningMaterialsPage } from '@/features/planning/PlanningMaterialsPage';
import { PlanningLayout } from '@/features/planning/PlanningLayout';
import { PlanningStagesPage } from '@/features/planning/PlanningStagesPage';
import { QaPage } from '@/features/qa/QaPage';
import { RecommendationsPage } from '@/features/recommendations/RecommendationsPage';
import { ProjectListRedirect } from '@/features/workspace/ProjectListRedirect';
import { WorkspacePage } from '@/features/workspace/WorkspacePage';
import { setUnauthorizedHandler } from '@/services/http';

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 15_000,
      retry: (failureCount, error) => {
        if (error && typeof error === 'object' && 'http_status' in error) {
          const status = Number((error as { http_status: number }).http_status);
          if (status >= 400 && status < 500) return false;
        }
        return failureCount < 1;
      },
    },
  },
});

function AuthBridge() {
  const navigate = useNavigate();
  useEffect(() => {
    setUnauthorizedHandler(() => {
      navigate('/login', { replace: true });
    });
  }, [navigate]);
  return null;
}

export function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <TooltipProvider>
        <BrowserRouter>
          <AuthBridge />
          <Routes>
            <Route path="/login" element={<LoginPage />} />
            <Route path="/student" element={<ProjectListRedirect />} />

            <Route element={<AppShell />}>
              <Route path="/student/:projectId">
                <Route index element={<Navigate to="workspace" replace />} />
                <Route path="workspace" element={<WorkspacePage />} />

                <Route path="literature" element={<LiteratureLayout />}>
                  <Route index element={<LiteratureListPage />} />
                  <Route path="reader/:paperId" element={<PaperReaderPage />} />
                  <Route path="compare" element={<PaperComparePage />} />
                </Route>

                <Route path="notes" element={<NotesPage />} />
                <Route path="notes/:noteId" element={<NotesPage />} />

                <Route path="qa" element={<QaPage />} />
                <Route path="qa/:sessionId" element={<QaPage />} />

                <Route path="planning" element={<PlanningLayout />}>
                  <Route index element={<Navigate to="candidates" replace />} />
                  <Route path="materials" element={<PlanningMaterialsPage />} />
                  <Route path="conditions" element={<PlanningConditionsPage />} />
                  <Route path="candidates" element={<PlanningCandidatesPage />} />
                  <Route path="stages" element={<PlanningStagesPage />} />
                  <Route path="studio" element={<Navigate to="../candidates" replace />} />
                </Route>

                <Route path="ai-studio" element={<Navigate to="../planning/candidates" replace />} />

                <Route path="experiments" element={<ExperimentsLayout />}>
                  <Route index element={<Navigate to="archives" replace />} />
                  <Route path="archives" element={<StageFileArchivesPage />} />
                  <Route path="archives/records" element={<ExperimentArchivesPage />} />
                  <Route path="archives/:experimentId" element={<ExperimentArchivesPage />} />
                  <Route path="schedule" element={<ExperimentSchedulePage />} />
                  <Route path="report" element={<StageReportPage />} />
                  <Route path="report/:reportId" element={<StageReportPage />} />
                </Route>

                <Route path="recommendations" element={<RecommendationsPage />} />
                <Route path="favorites" element={<RecommendationsPage favoritesOnly />} />
              </Route>

              <Route path="/mentor/overview" element={<MentorOverviewPage />} />
              <Route
                path="/mentor/projects/:projectId/experiments"
                element={<MentorInspectPage />}
              />
              <Route
                path="/mentor/projects/:projectId/experiments/:experimentId"
                element={<MentorInspectPage />}
              />
              <Route path="/mentor/projects/:projectId/guidance" element={<MentorGuidancePage />} />

              <Route path="/router/pipeline" element={<RouterPipelinePage />} />
              <Route path="/router/metrics" element={<RouterMetricsPage />} />
            </Route>

            <Route path="*" element={<Navigate to="/student" replace />} />
          </Routes>
          <ToastViewport />
        </BrowserRouter>
      </TooltipProvider>
    </QueryClientProvider>
  );
}

export default App;
