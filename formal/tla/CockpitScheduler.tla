---- MODULE CockpitScheduler ----
EXTENDS Integers, Sequences, FiniteSets, TLC

CONSTANTS
    MaxWorkers,     \* 2
    MaxQueued,      \* 2
    Engines         \* {"cpu", "gpu", "colab"}

ASSUME
    /\ MaxWorkers = 2
    /\ MaxQueued = 2
    /\ Engines = {"cpu", "gpu", "colab"}

Jobs == {"j1", "j2", "j3"}
ComputeJobs == {"j1", "j2"}
BuildJobs == {"j3"}
Targets == {"t1", "t2", "t3"}
Workers == {"w1", "w2"}

JobKind(j) == IF j \in ComputeJobs THEN "compute" ELSE "build"

JobTargets(j) ==
    CASE j = "j1" -> {"t1"}
      [] j = "j2" -> {"t2", "t3"}
      [] OTHER    -> {}

TargetJob(t) ==
    CASE t = "t1" -> "j1"
      [] OTHER    -> "j2"

TargetEngine(t) ==
    CASE t = "t3" -> "colab"
      [] OTHER    -> "gpu"

TargetIsGPUCUDA(t) == t \in {"t1", "t2"}
TargetIsHeavy(t) == t \in {"t1", "t2"}
TargetIsColab(t) == t = "t3"

BuildEngine(j) == "gpu"

VARIABLES
    scenario,               \* {"normal", "cancel_one", "shutdown"}
    closed,                 \* BOOLEAN: s.closed
    queue,                  \* Seq(Jobs) FIFO bounded by MaxQueued
    jobStatus,              \* [Jobs -> {"unsubmitted", "queued", "running", "completed", "failed", "canceled"}]
    submitAttempted,        \* [Jobs -> BOOLEAN]
    jobCancelSignal,        \* [Jobs -> BOOLEAN]
    persistedOnShutdown,    \* [Jobs -> BOOLEAN]
    persistedCount,         \* [Jobs -> 0..2]
    workerJob,              \* [Workers -> Jobs \cup {"none"}]
    targetPC,               \* [Targets -> {"idle", "need_rlock", "need_heavy", "need_gpu", "need_colab", "set_colab", "running", "done"}]
    targetOutcome,          \* [Targets -> {"none", "completed", "failed", "canceled"}]
    buildPC,                \* {"idle", "need_wlock", "running", "done"}
    buildOutcome,           \* {"none", "completed", "failed", "canceled"}
    wlockHolder,            \* [Engines -> {"none", "build"}]
    wlockWaiting,           \* [Engines -> BOOLEAN] (writer-preference)
    rlockCount,             \* [Engines -> 0..Cardinality(Targets)]
    targetHoldsRLock,       \* [Targets -> BOOLEAN]
    heavyLocalHolder,       \* Targets \cup {"none"}
    gpuLocalHolder,         \* Targets \cup {"none"}
    colabHolder,            \* Targets \cup {"none"}
    colabTouched,           \* BOOLEAN
    cancelBudget,           \* 0..1
    shutdownPhase,          \* {"none", "waiting", "recheck_colab", "done"}
    hadColabCaptured,       \* BOOLEAN
    colabOrphanStopCalled   \* BOOLEAN

vars == <<scenario, closed, queue, jobStatus, submitAttempted, jobCancelSignal,
          persistedOnShutdown, persistedCount, workerJob, targetPC,
          targetOutcome, buildPC, buildOutcome, wlockHolder, wlockWaiting,
          rlockCount, targetHoldsRLock, heavyLocalHolder, gpuLocalHolder,
          colabHolder, colabTouched, cancelBudget, shutdownPhase,
          hadColabCaptured, colabOrphanStopCalled>>

TerminalStatuses == {"completed", "failed", "canceled"}

AllSubmittedJobsDone ==
    \A j \in Jobs :
        /\ submitAttempted[j]
        /\ (jobStatus[j] \in ({"unsubmitted"} \cup TerminalStatuses))

AllDone ==
    /\ AllSubmittedJobsDone
    /\ \A w \in Workers : workerJob[w] = "none"
    /\ (scenario = "shutdown" => shutdownPhase = "done")
    /\ (scenario = "cancel_one" => cancelBudget = 0 \/ \A j \in Jobs : jobStatus[j] \in TerminalStatuses)

TypeOK ==
    /\ scenario \in {"normal", "cancel_one", "shutdown"}
    /\ closed \in BOOLEAN
    /\ Len(queue) <= MaxQueued
    /\ jobStatus \in [Jobs -> {"unsubmitted", "queued", "running"} \cup TerminalStatuses]
    /\ submitAttempted \in [Jobs -> BOOLEAN]
    /\ jobCancelSignal \in [Jobs -> BOOLEAN]
    /\ persistedOnShutdown \in [Jobs -> BOOLEAN]
    /\ persistedCount \in [Jobs -> 0..2]
    /\ workerJob \in [Workers -> Jobs \cup {"none"}]
    /\ targetPC \in [Targets -> {"idle", "need_rlock", "need_heavy", "need_gpu", "need_colab", "set_colab", "running", "done"}]
    /\ targetOutcome \in [Targets -> {"none", "completed", "failed", "canceled"}]
    /\ buildPC \in {"idle", "need_wlock", "running", "done"}
    /\ buildOutcome \in {"none", "completed", "failed", "canceled"}
    /\ wlockHolder \in [Engines -> {"none", "build"}]
    /\ wlockWaiting \in [Engines -> BOOLEAN]
    /\ rlockCount \in [Engines -> 0..Cardinality(Targets)]
    /\ targetHoldsRLock \in [Targets -> BOOLEAN]
    /\ heavyLocalHolder \in Targets \cup {"none"}
    /\ gpuLocalHolder \in Targets \cup {"none"}
    /\ colabHolder \in Targets \cup {"none"}
    /\ colabTouched \in BOOLEAN
    /\ cancelBudget \in 0..1
    /\ shutdownPhase \in {"none", "waiting", "recheck_colab", "done"}
    /\ hadColabCaptured \in BOOLEAN
    /\ colabOrphanStopCalled \in BOOLEAN

Init ==
    /\ scenario \in {"normal", "cancel_one", "shutdown"}
    /\ closed = FALSE
    /\ queue = <<>>
    /\ jobStatus = [j \in Jobs |-> "unsubmitted"]
    /\ submitAttempted = [j \in Jobs |-> FALSE]
    /\ jobCancelSignal = [j \in Jobs |-> FALSE]
    /\ persistedOnShutdown = [j \in Jobs |-> FALSE]
    /\ persistedCount = [j \in Jobs |-> 0]
    /\ workerJob = [w \in Workers |-> "none"]
    /\ targetPC = [t \in Targets |-> "idle"]
    /\ targetOutcome = [t \in Targets |-> "none"]
    /\ buildPC = "idle"
    /\ buildOutcome = "none"
    /\ wlockHolder = [e \in Engines |-> "none"]
    /\ wlockWaiting = [e \in Engines |-> FALSE]
    /\ rlockCount = [e \in Engines |-> 0]
    /\ targetHoldsRLock = [t \in Targets |-> FALSE]
    /\ heavyLocalHolder = "none"
    /\ gpuLocalHolder = "none"
    /\ colabHolder = "none"
    /\ colabTouched = FALSE
    /\ cancelBudget = IF scenario = "cancel_one" THEN 1 ELSE 0
    /\ shutdownPhase = "none"
    /\ hadColabCaptured = FALSE
    /\ colabOrphanStopCalled = FALSE

\* SubmitCompute / SubmitBuild: enqueue if not closed and queue not full; reject cleanly if closed.
SubmitCompute(j) ==
    /\ j \in ComputeJobs
    /\ ~submitAttempted[j]
    /\ IF closed
       THEN /\ submitAttempted' = [submitAttempted EXCEPT ![j] = TRUE]
            /\ UNCHANGED <<scenario, closed, queue, jobStatus, jobCancelSignal,
                          persistedOnShutdown, persistedCount, workerJob, targetPC,
                          targetOutcome, buildPC, buildOutcome, wlockHolder, wlockWaiting,
                          rlockCount, targetHoldsRLock, heavyLocalHolder, gpuLocalHolder,
                          colabHolder, colabTouched, cancelBudget, shutdownPhase,
                          hadColabCaptured, colabOrphanStopCalled>>
       ELSE /\ Len(queue) < MaxQueued
            /\ submitAttempted' = [submitAttempted EXCEPT ![j] = TRUE]
            /\ queue' = Append(queue, j)
            /\ jobStatus' = [jobStatus EXCEPT ![j] = "queued"]
            /\ UNCHANGED <<scenario, closed, jobCancelSignal, persistedOnShutdown,
                          persistedCount, workerJob, targetPC, targetOutcome,
                          buildPC, buildOutcome, wlockHolder, wlockWaiting,
                          rlockCount, targetHoldsRLock, heavyLocalHolder, gpuLocalHolder,
                          colabHolder, colabTouched, cancelBudget, shutdownPhase,
                          hadColabCaptured, colabOrphanStopCalled>>

SubmitBuild(j) ==
    /\ j \in BuildJobs
    /\ ~submitAttempted[j]
    /\ IF closed
       THEN /\ submitAttempted' = [submitAttempted EXCEPT ![j] = TRUE]
            /\ UNCHANGED <<scenario, closed, queue, jobStatus, jobCancelSignal,
                          persistedOnShutdown, persistedCount, workerJob, targetPC,
                          targetOutcome, buildPC, buildOutcome, wlockHolder, wlockWaiting,
                          rlockCount, targetHoldsRLock, heavyLocalHolder, gpuLocalHolder,
                          colabHolder, colabTouched, cancelBudget, shutdownPhase,
                          hadColabCaptured, colabOrphanStopCalled>>
       ELSE /\ Len(queue) < MaxQueued
            /\ submitAttempted' = [submitAttempted EXCEPT ![j] = TRUE]
            /\ queue' = Append(queue, j)
            /\ jobStatus' = [jobStatus EXCEPT ![j] = "queued"]
            /\ UNCHANGED <<scenario, closed, jobCancelSignal, persistedOnShutdown,
                          persistedCount, workerJob, targetPC, targetOutcome,
                          buildPC, buildOutcome, wlockHolder, wlockWaiting,
                          rlockCount, targetHoldsRLock, heavyLocalHolder, gpuLocalHolder,
                          colabHolder, colabTouched, cancelBudget, shutdownPhase,
                          hadColabCaptured, colabOrphanStopCalled>>

\* WorkerPop: idle worker pulls job from FIFO queue; if canceled while queued, skips;
\* otherwise marks job running and activates its targets or build step.
WorkerPop(w) ==
    /\ workerJob[w] = "none"
    /\ Len(queue) > 0
    /\ LET j == Head(queue) IN
       /\ queue' = Tail(queue)
       /\ IF jobStatus[j] = "queued"
          THEN /\ jobStatus' = [jobStatus EXCEPT ![j] = "running"]
               /\ workerJob' = [workerJob EXCEPT ![w] = j]
               /\ IF j \in ComputeJobs
                  THEN /\ targetPC' = [t \in Targets |->
                                        IF t \in JobTargets(j) THEN "need_rlock" ELSE targetPC[t]]
                       /\ UNCHANGED buildPC
                  ELSE /\ buildPC' = "need_wlock"
                       /\ UNCHANGED targetPC
          ELSE /\ UNCHANGED <<jobStatus, workerJob, targetPC, buildPC>>
       /\ UNCHANGED <<scenario, closed, submitAttempted, jobCancelSignal,
                     persistedOnShutdown, persistedCount, targetOutcome, buildOutcome,
                     wlockHolder, wlockWaiting, rlockCount, targetHoldsRLock,
                     heavyLocalHolder, gpuLocalHolder, colabHolder, colabTouched,
                     cancelBudget, shutdownPhase, hadColabCaptured, colabOrphanStopCalled>>

\* BuildAcquireWLock: writer-preference RWMutex on engineBuildMu[BuildEngine("j3")].
BuildRequestWLock ==
    LET e == BuildEngine("j3") IN
    /\ buildPC = "need_wlock"
    /\ ~wlockWaiting[e]
    /\ wlockWaiting' = [wlockWaiting EXCEPT ![e] = TRUE]
    /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted, jobCancelSignal,
                  persistedOnShutdown, persistedCount, workerJob, targetPC,
                  targetOutcome, buildPC, buildOutcome, wlockHolder, rlockCount,
                  targetHoldsRLock, heavyLocalHolder, gpuLocalHolder, colabHolder,
                  colabTouched, cancelBudget, shutdownPhase, hadColabCaptured,
                  colabOrphanStopCalled>>

BuildAcquireWLock ==
    LET e == BuildEngine("j3") IN
    /\ buildPC = "need_wlock"
    /\ wlockHolder[e] = "none"
    /\ rlockCount[e] = 0
    /\ wlockHolder' = [wlockHolder EXCEPT ![e] = "build"]
    /\ wlockWaiting' = [wlockWaiting EXCEPT ![e] = FALSE]
    /\ buildPC' = "running"
    /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted, jobCancelSignal,
                  persistedOnShutdown, persistedCount, workerJob, targetPC,
                  targetOutcome, buildOutcome, rlockCount, targetHoldsRLock,
                  heavyLocalHolder, gpuLocalHolder, colabHolder, colabTouched,
                  cancelBudget, shutdownPhase, hadColabCaptured, colabOrphanStopCalled>>

BuildRunAndFinish(w) ==
    /\ workerJob[w] = "j3"
    /\ buildPC = "running"
    /\ LET e == BuildEngine("j3")
           outcome == IF jobCancelSignal["j3"] THEN "canceled" ELSE "completed"
       IN
       /\ buildPC' = "done"
       /\ buildOutcome' = outcome
       /\ wlockHolder' = [wlockHolder EXCEPT ![e] = "none"]
       /\ jobStatus' = [jobStatus EXCEPT !["j3"] = outcome]
       /\ workerJob' = [workerJob EXCEPT ![w] = "none"]
       \* Build jobs are NOT persisted to history/jobs.jsonl.
       /\ UNCHANGED <<scenario, closed, queue, submitAttempted, jobCancelSignal,
                     persistedOnShutdown, persistedCount, targetPC, targetOutcome,
                     wlockWaiting, rlockCount, targetHoldsRLock, heavyLocalHolder,
                     gpuLocalHolder, colabHolder, colabTouched, cancelBudget,
                     shutdownPhase, hadColabCaptured, colabOrphanStopCalled>>

\* Next lock phase helper for deterministic order:
\* engineBuildMu.RLock -> heavyLocalSem -> gpuLocalSem -> colabSem -> set_colab/running.
NextPhaseAfterRLock(t) ==
    IF TargetIsHeavy(t) THEN "need_heavy"
    ELSE IF TargetIsGPUCUDA(t) THEN "need_gpu"
    ELSE IF TargetIsColab(t) THEN "need_colab"
    ELSE "running"

NextPhaseAfterHeavy(t) ==
    IF TargetIsGPUCUDA(t) THEN "need_gpu"
    ELSE IF TargetIsColab(t) THEN "need_colab"
    ELSE "running"

NextPhaseAfterGPU(t) ==
    IF TargetIsColab(t) THEN "need_colab"
    ELSE "running"

\* TargetAcquireRLock: non-cancelable RLock, blocks when writer holds or waits.
TargetAcquireRLock(t) ==
    LET e == TargetEngine(t) IN
    /\ targetPC[t] = "need_rlock"
    /\ wlockHolder[e] = "none"
    /\ ~wlockWaiting[e]
    /\ rlockCount' = [rlockCount EXCEPT ![e] = rlockCount[e] + 1]
    /\ targetHoldsRLock' = [targetHoldsRLock EXCEPT ![t] = TRUE]
    /\ targetPC' = [targetPC EXCEPT ![t] = NextPhaseAfterRLock(t)]
    /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted, jobCancelSignal,
                  persistedOnShutdown, persistedCount, workerJob, targetOutcome,
                  buildPC, buildOutcome, wlockHolder, wlockWaiting,
                  heavyLocalHolder, gpuLocalHolder, colabHolder, colabTouched,
                  cancelBudget, shutdownPhase, hadColabCaptured, colabOrphanStopCalled>>

ReleaseTargetLocks(t) ==
    LET e == TargetEngine(t) IN
    /\ IF targetHoldsRLock[t]
       THEN /\ rlockCount' = [rlockCount EXCEPT ![e] = rlockCount[e] - 1]
            /\ targetHoldsRLock' = [targetHoldsRLock EXCEPT ![t] = FALSE]
       ELSE UNCHANGED <<rlockCount, targetHoldsRLock>>
    /\ IF heavyLocalHolder = t THEN heavyLocalHolder' = "none" ELSE UNCHANGED heavyLocalHolder
    /\ IF gpuLocalHolder = t THEN gpuLocalHolder' = "none" ELSE UNCHANGED gpuLocalHolder
    /\ IF colabHolder = t THEN colabHolder' = "none" ELSE UNCHANGED colabHolder

\* Cancelable semaphore acquisition steps: heavyLocalSem, gpuLocalSem, colabSem.
TargetAcquireHeavySem(t) ==
    LET j == TargetJob(t) IN
    /\ targetPC[t] = "need_heavy"
    /\ IF jobCancelSignal[j]
       THEN /\ ReleaseTargetLocks(t)
            /\ targetPC' = [targetPC EXCEPT ![t] = "done"]
            /\ targetOutcome' = [targetOutcome EXCEPT ![t] = "canceled"]
            /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted,
                          jobCancelSignal, persistedOnShutdown, persistedCount,
                          workerJob, buildPC, buildOutcome, wlockHolder, wlockWaiting,
                          colabTouched, cancelBudget, shutdownPhase, hadColabCaptured,
                          colabOrphanStopCalled>>
       ELSE /\ heavyLocalHolder = "none"
            /\ heavyLocalHolder' = t
            /\ targetPC' = [targetPC EXCEPT ![t] = NextPhaseAfterHeavy(t)]
            /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted,
                          jobCancelSignal, persistedOnShutdown, persistedCount,
                          workerJob, targetOutcome, buildPC, buildOutcome,
                          wlockHolder, wlockWaiting, rlockCount, targetHoldsRLock,
                          gpuLocalHolder, colabHolder, colabTouched, cancelBudget,
                          shutdownPhase, hadColabCaptured, colabOrphanStopCalled>>

TargetAcquireGPUSem(t) ==
    LET j == TargetJob(t) IN
    /\ targetPC[t] = "need_gpu"
    /\ IF jobCancelSignal[j]
       THEN /\ ReleaseTargetLocks(t)
            /\ targetPC' = [targetPC EXCEPT ![t] = "done"]
            /\ targetOutcome' = [targetOutcome EXCEPT ![t] = "canceled"]
            /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted,
                          jobCancelSignal, persistedOnShutdown, persistedCount,
                          workerJob, buildPC, buildOutcome, wlockHolder, wlockWaiting,
                          colabTouched, cancelBudget, shutdownPhase, hadColabCaptured,
                          colabOrphanStopCalled>>
       ELSE /\ gpuLocalHolder = "none"
            /\ gpuLocalHolder' = t
            /\ targetPC' = [targetPC EXCEPT ![t] = NextPhaseAfterGPU(t)]
            /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted,
                          jobCancelSignal, persistedOnShutdown, persistedCount,
                          workerJob, targetOutcome, buildPC, buildOutcome,
                          wlockHolder, wlockWaiting, rlockCount, targetHoldsRLock,
                          heavyLocalHolder, colabHolder, colabTouched, cancelBudget,
                          shutdownPhase, hadColabCaptured, colabOrphanStopCalled>>

TargetAcquireColabSem(t) ==
    LET j == TargetJob(t) IN
    /\ targetPC[t] = "need_colab"
    /\ IF jobCancelSignal[j]
       THEN /\ ReleaseTargetLocks(t)
            /\ targetPC' = [targetPC EXCEPT ![t] = "done"]
            /\ targetOutcome' = [targetOutcome EXCEPT ![t] = "canceled"]
            /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted,
                          jobCancelSignal, persistedOnShutdown, persistedCount,
                          workerJob, buildPC, buildOutcome, wlockHolder, wlockWaiting,
                          colabTouched, cancelBudget, shutdownPhase, hadColabCaptured,
                          colabOrphanStopCalled>>
       ELSE /\ colabHolder = "none"
            /\ colabHolder' = t
            /\ targetPC' = [targetPC EXCEPT ![t] = "set_colab"]
            /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted,
                          jobCancelSignal, persistedOnShutdown, persistedCount,
                          workerJob, targetOutcome, buildPC, buildOutcome,
                          wlockHolder, wlockWaiting, rlockCount, targetHoldsRLock,
                          heavyLocalHolder, gpuLocalHolder, colabTouched, cancelBudget,
                          shutdownPhase, hadColabCaptured, colabOrphanStopCalled>>

TargetAcquireSemaphores(t) ==
    \/ TargetAcquireHeavySem(t)
    \/ TargetAcquireGPUSem(t)
    \/ TargetAcquireColabSem(t)

\* Sets s.colabTouched = true under s.mu after acquiring locks (scheduler.go:568).
TargetSetColabTouched(t) ==
    /\ targetPC[t] = "set_colab"
    /\ colabTouched' = TRUE
    /\ targetPC' = [targetPC EXCEPT ![t] = "running"]
    /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted, jobCancelSignal,
                  persistedOnShutdown, persistedCount, workerJob, targetOutcome,
                  buildPC, buildOutcome, wlockHolder, wlockWaiting, rlockCount,
                  targetHoldsRLock, heavyLocalHolder, gpuLocalHolder, colabHolder,
                  cancelBudget, shutdownPhase, hadColabCaptured, colabOrphanStopCalled>>

TargetRunAndFinish(t) ==
    LET j == TargetJob(t)
        outcome == IF jobCancelSignal[j] THEN "canceled" ELSE "completed"
    IN
    /\ targetPC[t] = "running"
    /\ ReleaseTargetLocks(t)
    /\ targetPC' = [targetPC EXCEPT ![t] = "done"]
    /\ targetOutcome' = [targetOutcome EXCEPT ![t] = outcome]
    /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted, jobCancelSignal,
                  persistedOnShutdown, persistedCount, workerJob, buildPC, buildOutcome,
                  wlockHolder, wlockWaiting, colabTouched, cancelBudget, shutdownPhase,
                  hadColabCaptured, colabOrphanStopCalled>>

ComputeJobFinish(w) ==
    LET j == workerJob[w] IN
    /\ j \in ComputeJobs
    /\ \A t \in JobTargets(j) : targetPC[t] = "done"
    /\ LET finalStatus ==
               IF jobCancelSignal[j] \/ (\A t \in JobTargets(j) : targetOutcome[t] = "canceled")
               THEN "canceled"
               ELSE IF \E t \in JobTargets(j) : targetOutcome[t] = "failed"
               THEN "failed"
               ELSE "completed"
       IN
       /\ jobStatus' = [jobStatus EXCEPT ![j] = finalStatus]
       /\ workerJob' = [workerJob EXCEPT ![w] = "none"]
       /\ IF ~persistedOnShutdown[j]
          THEN persistedCount' = [persistedCount EXCEPT ![j] = persistedCount[j] + 1]
          ELSE UNCHANGED persistedCount
       /\ UNCHANGED <<scenario, closed, queue, submitAttempted, jobCancelSignal,
                     persistedOnShutdown, targetPC, targetOutcome, buildPC,
                     buildOutcome, wlockHolder, wlockWaiting, rlockCount,
                     targetHoldsRLock, heavyLocalHolder, gpuLocalHolder,
                     colabHolder, colabTouched, cancelBudget, shutdownPhase,
                     hadColabCaptured, colabOrphanStopCalled>>

CancelJob(j) ==
    /\ scenario = "cancel_one"
    /\ cancelBudget > 0
    /\ jobStatus[j] \in {"queued", "running"}
    /\ cancelBudget' = cancelBudget - 1
    /\ IF jobStatus[j] = "queued"
       THEN /\ jobStatus' = [jobStatus EXCEPT ![j] = "canceled"]
            /\ IF j \in ComputeJobs
               THEN persistedCount' = [persistedCount EXCEPT ![j] = persistedCount[j] + 1]
               ELSE UNCHANGED persistedCount
            /\ UNCHANGED jobCancelSignal
       ELSE /\ jobCancelSignal' = [jobCancelSignal EXCEPT ![j] = TRUE]
            /\ UNCHANGED <<jobStatus, persistedCount>>
    /\ UNCHANGED <<scenario, closed, queue, submitAttempted, persistedOnShutdown,
                  workerJob, targetPC, targetOutcome, buildPC, buildOutcome,
                  wlockHolder, wlockWaiting, rlockCount, targetHoldsRLock,
                  heavyLocalHolder, gpuLocalHolder, colabHolder, colabTouched,
                  shutdownPhase, hadColabCaptured, colabOrphanStopCalled>>

HasActiveColabTargetLocked ==
    \E j \in ComputeJobs :
        jobStatus[j] = "running" /\ (\E t \in JobTargets(j) : TargetIsColab(t))

\* ShutdownStart: EX-B8.3 fix captures colabTouched \/ HasActiveColabTargetLocked under s.mu.
ShutdownStart ==
    /\ scenario = "shutdown"
    /\ shutdownPhase = "none"
    /\ closed' = TRUE
    /\ shutdownPhase' = "waiting"
    /\ hadColabCaptured' = (colabTouched \/ HasActiveColabTargetLocked)
    /\ jobStatus' = [j \in Jobs |->
                       IF jobStatus[j] = "queued" THEN "canceled" ELSE jobStatus[j]]
    /\ jobCancelSignal' = [j \in Jobs |->
                             IF jobStatus[j] = "running" THEN TRUE ELSE jobCancelSignal[j]]
    /\ persistedOnShutdown' = [j \in Jobs |->
                                 IF j \in ComputeJobs /\ jobStatus[j] \in {"queued", "running"}
                                 THEN TRUE
                                 ELSE persistedOnShutdown[j]]
    /\ persistedCount' = [j \in Jobs |->
                            IF j \in ComputeJobs /\ jobStatus[j] \in {"queued", "running"}
                            THEN persistedCount[j] + 1
                            ELSE persistedCount[j]]
    /\ UNCHANGED <<scenario, queue, submitAttempted, workerJob, targetPC,
                  targetOutcome, buildPC, buildOutcome, wlockHolder, wlockWaiting,
                  rlockCount, targetHoldsRLock, heavyLocalHolder, gpuLocalHolder,
                  colabHolder, colabTouched, cancelBudget, colabOrphanStopCalled>>

ShutdownWaitDone ==
    /\ shutdownPhase = "waiting"
    /\ \A w \in Workers : workerJob[w] = "none"
    /\ Len(queue) = 0 \/ (\A i \in 1..Len(queue) : jobStatus[queue[i]] = "canceled")
    /\ shutdownPhase' = "recheck_colab"
    /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted, jobCancelSignal,
                  persistedOnShutdown, persistedCount, workerJob, targetPC,
                  targetOutcome, buildPC, buildOutcome, wlockHolder, wlockWaiting,
                  rlockCount, targetHoldsRLock, heavyLocalHolder, gpuLocalHolder,
                  colabHolder, colabTouched, cancelBudget, hadColabCaptured,
                  colabOrphanStopCalled>>

\* Models ctx.Done() expiring during Shutdown while workers may still be unwinding.
ShutdownCtxExpire ==
    /\ shutdownPhase = "waiting"
    /\ shutdownPhase' = "recheck_colab"
    /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted, jobCancelSignal,
                  persistedOnShutdown, persistedCount, workerJob, targetPC,
                  targetOutcome, buildPC, buildOutcome, wlockHolder, wlockWaiting,
                  rlockCount, targetHoldsRLock, heavyLocalHolder, gpuLocalHolder,
                  colabHolder, colabTouched, cancelBudget, hadColabCaptured,
                  colabOrphanStopCalled>>

\* EX-B8.3 fix: re-reads s.colabTouched under s.mu before invoking ColabStop(orphans).
ShutdownColabOrphanStop ==
    /\ shutdownPhase = "recheck_colab"
    /\ LET finalHadColab == hadColabCaptured \/ colabTouched IN
       /\ colabOrphanStopCalled' = finalHadColab
       /\ shutdownPhase' = "done"
    /\ UNCHANGED <<scenario, closed, queue, jobStatus, submitAttempted, jobCancelSignal,
                  persistedOnShutdown, persistedCount, workerJob, targetPC,
                  targetOutcome, buildPC, buildOutcome, wlockHolder, wlockWaiting,
                  rlockCount, targetHoldsRLock, heavyLocalHolder, gpuLocalHolder,
                  colabHolder, colabTouched, cancelBudget, hadColabCaptured>>

StutterWhenAllDone ==
    /\ AllDone
    /\ UNCHANGED vars

Next ==
    \/ (\E j \in Jobs : SubmitCompute(j) \/ SubmitBuild(j) \/ CancelJob(j))
    \/ (\E w \in Workers : WorkerPop(w) \/ BuildRunAndFinish(w) \/ ComputeJobFinish(w))
    \/ BuildRequestWLock
    \/ BuildAcquireWLock
    \/ (\E t \in Targets :
            \/ TargetAcquireRLock(t)
            \/ TargetAcquireSemaphores(t)
            \/ TargetSetColabTouched(t)
            \/ TargetRunAndFinish(t))
    \/ ShutdownStart
    \/ ShutdownWaitDone
    \/ ShutdownCtxExpire
    \/ ShutdownColabOrphanStop
    \/ StutterWhenAllDone

Spec == Init /\ [][Next]_vars /\ WF_vars(Next)

\* ---------------------------------------------------------------------------
\* Safety Invariants
\* ---------------------------------------------------------------------------

NoMutualExclusionViolation ==
    /\ \A e \in Engines : (wlockHolder[e] = "build") => (rlockCount[e] = 0)
    /\ (buildPC = "running") =>
           (\A t \in Targets : (targetPC[t] = "running") => (TargetEngine(t) # BuildEngine("j3")))
    /\ Cardinality({t \in Targets : targetPC[t] = "running" /\ TargetIsHeavy(t)}) <= 1
    /\ Cardinality({t \in Targets : targetPC[t] = "running" /\ TargetIsGPUCUDA(t)}) <= 1
    /\ Cardinality({t \in Targets : targetPC[t] = "running" /\ TargetIsColab(t)}) <= 1
    /\ \A t \in Targets :
           (targetPC[t] = "running") =>
               /\ targetHoldsRLock[t]
               /\ (TargetIsHeavy(t) => heavyLocalHolder = t)
               /\ (TargetIsGPUCUDA(t) => gpuLocalHolder = t)
               /\ (TargetIsColab(t) => colabHolder = t)

NoBuildPersisted ==
    \A j \in BuildJobs : persistedCount[j] = 0

AtMostOnceComputePersist ==
    \A j \in ComputeJobs : persistedCount[j] <= 1

ShutdownColabSafetyNetComplete ==
    (shutdownPhase = "done" /\ colabTouched) => colabOrphanStopCalled

Safety ==
    /\ TypeOK
    /\ NoMutualExclusionViolation
    /\ NoBuildPersisted
    /\ AtMostOnceComputePersist
    /\ ShutdownColabSafetyNetComplete

\* ---------------------------------------------------------------------------
\* Action & Temporal Liveness Properties
\* ---------------------------------------------------------------------------

ValidStatusTransitions ==
    [][\A j \in Jobs :
        /\ (jobStatus[j] = "unsubmitted") => (jobStatus'[j] \in {"unsubmitted", "queued"})
        /\ (jobStatus[j] = "queued") => (jobStatus'[j] \in {"queued", "running", "canceled"})
        /\ (jobStatus[j] = "running") => (jobStatus'[j] \in {"running"} \cup TerminalStatuses)
        /\ (jobStatus[j] \in TerminalStatuses) => (jobStatus'[j] = jobStatus[j])
    ]_vars

AllJobsEventuallyTerminate ==
    /\ \A j \in Jobs : (jobStatus[j] \in {"queued", "running"}) ~> (jobStatus[j] \in TerminalStatuses)
    /\ (scenario = "normal") => <>(\A j \in Jobs : jobStatus[j] \in {"completed", "failed"})

AllLocksEventuallyFree ==
    <>(/\ \A e \in Engines : wlockHolder[e] = "none" /\ rlockCount[e] = 0
       /\ heavyLocalHolder = "none"
       /\ gpuLocalHolder = "none"
       /\ colabHolder = "none")

ShutdownEventuallyCompletes ==
    (scenario = "shutdown") => <>(shutdownPhase = "done")

====
