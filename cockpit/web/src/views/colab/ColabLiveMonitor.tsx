import type { connectSseStream } from "../../api/sse";
import { ActiveJobBar } from "../../components/ActiveJobBar";
import type { JobRecord } from "../../types/api";

export interface ColabLiveMonitorProps {
  jobId: string | null;
  onJobCompleted: (job: JobRecord) => void;
  connectFn?: typeof connectSseStream;
}

export function ColabLiveMonitor({
  jobId,
  onJobCompleted,
  connectFn,
}: ColabLiveMonitorProps) {
  if (!jobId) {
    return null;
  }

  return (
    <ActiveJobBar
      jobId={jobId}
      title="Suivi live Google Colab"
      defaultLogsExpanded={true}
      onJobCompleted={onJobCompleted}
      connectFn={connectFn}
    />
  );
}
