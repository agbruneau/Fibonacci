---- MODULE ProcessSupervision ----
EXTENDS Integers, FiniteSets, TLC

CONSTANTS
    OSKinds,        \* {"windows", "posix"}
    ProcModes       \* {"local", "wsl", "colab_coop"}

ASSUME
    /\ OSKinds = {"windows", "posix"}
    /\ ProcModes = {"local", "wsl", "colab_coop"}

Milestones == {0, 5, 8, 35, 38}

VARIABLES
    osKind,             \* "windows" or "posix"
    procMode,           \* "local", "wsl", or "colab_coop"
    isColab,            \* BOOLEAN
    clock,              \* Milestones: 0, 5, 8, 35, 38
    phase,              \* {"init", "prealloc", "started", "running", "canceling", "done", "crashed"}
    exitOutcome,        \* {"none", "normal", "canceled", "crashed"}
    rootJobAttached,    \* BOOLEAN (Windows InitProcessSupervision root KILL_ON_JOB_CLOSE)
    preJobAllocated,    \* BOOLEAN (newPreallocatedJobObject)
    childJobAttached,   \* BOOLEAN (preJob.attach(pid))
    localPgAlive,       \* BOOLEAN (native child / wsl.exe / POSIX pgid)
    grandchildAlive,    \* BOOLEAN (grandchild process spawned inside group/job)
    wslPgAlive,         \* BOOLEAN (WSL2 inner process group inside wsl_supervisor.py)
    stdinEOF,           \* BOOLEAN (stdin pipe closed)
    wslTermSent,        \* BOOLEAN (wsl_supervisor.py sent SIGTERM to pgid)
    wslWatcherDone,     \* BOOLEAN (wsl_supervisor.py exited after cleanup)
    spillExists,        \* BOOLEAN
    spillCleaned,       \* BOOLEAN
    colabSessionActive, \* BOOLEAN
    colabFallbackCalled,\* BOOLEAN (colab.go:536-540 fallback ColabStop safety net)
    goAlive             \* BOOLEAN

vars == <<osKind, procMode, isColab, clock, phase, exitOutcome,
          rootJobAttached, preJobAllocated, childJobAttached,
          localPgAlive, grandchildAlive, wslPgAlive, stdinEOF,
          wslTermSent, wslWatcherDone, spillExists, spillCleaned,
          colabSessionActive, colabFallbackCalled, goAlive>>

InnerGrace ==
    CASE procMode = "wsl"        -> (IF isColab THEN 35 ELSE 5)
      [] procMode = "colab_coop" -> 35
      [] OTHER                   -> 0

OuterGrace ==
    CASE procMode = "wsl"        -> InnerGrace + 3
      [] procMode = "colab_coop" -> 35
      [] OTHER                   -> 0

AllDone ==
    /\ phase \in {"done", "crashed"}
    /\ ~goAlive
    /\ ~localPgAlive
    /\ ~grandchildAlive
    /\ ~wslPgAlive
    /\ (procMode = "wsl" => wslWatcherDone)

TypeOK ==
    /\ osKind \in OSKinds
    /\ procMode \in ProcModes
    /\ isColab \in BOOLEAN
    /\ clock \in Milestones
    /\ phase \in {"init", "prealloc", "started", "running", "canceling", "fallback_stop", "done", "crashed"}
    /\ exitOutcome \in {"none", "normal", "canceled", "crashed"}
    /\ rootJobAttached \in BOOLEAN
    /\ preJobAllocated \in BOOLEAN
    /\ childJobAttached \in BOOLEAN
    /\ localPgAlive \in BOOLEAN
    /\ grandchildAlive \in BOOLEAN
    /\ wslPgAlive \in BOOLEAN
    /\ stdinEOF \in BOOLEAN
    /\ wslTermSent \in BOOLEAN
    /\ wslWatcherDone \in BOOLEAN
    /\ spillExists \in BOOLEAN
    /\ spillCleaned \in BOOLEAN
    /\ colabSessionActive \in BOOLEAN
    /\ colabFallbackCalled \in BOOLEAN
    /\ goAlive \in BOOLEAN

Init ==
    /\ osKind \in OSKinds
    /\ procMode \in ProcModes
    /\ (procMode = "wsl") => (osKind = "windows")
    /\ isColab \in (IF procMode = "colab_coop" THEN {TRUE}
                    ELSE IF procMode = "wsl" THEN {TRUE, FALSE}
                    ELSE {FALSE})
    /\ clock = 0
    /\ phase = "init"
    /\ exitOutcome = "none"
    /\ rootJobAttached = FALSE
    /\ preJobAllocated = FALSE
    /\ childJobAttached = FALSE
    /\ localPgAlive = FALSE
    /\ grandchildAlive = FALSE
    /\ wslPgAlive = FALSE
    /\ stdinEOF = FALSE
    /\ wslTermSent = FALSE
    /\ wslWatcherDone = FALSE
    /\ spillExists = FALSE
    /\ spillCleaned = FALSE
    /\ colabSessionActive = FALSE
    /\ colabFallbackCalled = FALSE
    /\ goAlive = TRUE

\* EX-B8.1: InitProcessSupervision attaches root Job Object on Windows (no-op on POSIX).
InitRootSupervision ==
    /\ phase = "init"
    /\ rootJobAttached' = (osKind = "windows")
    /\ phase' = "prealloc"
    /\ UNCHANGED <<osKind, procMode, isColab, clock, exitOutcome, preJobAllocated,
                  childJobAttached, localPgAlive, grandchildAlive, wslPgAlive,
                  stdinEOF, wslTermSent, wslWatcherDone, spillExists, spillCleaned,
                  colabSessionActive, colabFallbackCalled, goAlive>>

\* EX-B8.2: newPreallocatedJobObject() before cmd.Start().
PreallocateAndStart ==
    /\ phase = "prealloc"
    /\ preJobAllocated' = TRUE
    /\ localPgAlive' = TRUE
    /\ wslPgAlive' = (procMode = "wsl")
    /\ spillExists' = TRUE
    /\ colabSessionActive' = isColab
    /\ phase' = "started"
    /\ UNCHANGED <<osKind, procMode, isColab, clock, exitOutcome, rootJobAttached,
                  childJobAttached, grandchildAlive, stdinEOF, wslTermSent,
                  wslWatcherDone, spillCleaned, colabFallbackCalled, goAlive>>

\* Child spawns a grandchild process (may happen in the window before AttachJobObject).
SpawnGrandchild ==
    /\ phase \in {"started", "running"}
    /\ localPgAlive
    /\ ~grandchildAlive
    /\ grandchildAlive' = TRUE
    /\ UNCHANGED <<osKind, procMode, isColab, clock, phase, exitOutcome,
                  rootJobAttached, preJobAllocated, childJobAttached, localPgAlive,
                  wslPgAlive, stdinEOF, wslTermSent, wslWatcherDone, spillExists,
                  spillCleaned, colabSessionActive, colabFallbackCalled, goAlive>>

\* EX-B8.2: attach(pid) immediately after cmd.Start().
AttachJobObject ==
    /\ phase = "started"
    /\ childJobAttached' = TRUE
    /\ phase' = "running"
    /\ UNCHANGED <<osKind, procMode, isColab, clock, exitOutcome, rootJobAttached,
                  preJobAllocated, localPgAlive, grandchildAlive, wslPgAlive,
                  stdinEOF, wslTermSent, wslWatcherDone, spillExists, spillCleaned,
                  colabSessionActive, colabFallbackCalled, goAlive>>

\* Normal target exit with clean spill and Colab teardown.
NormalExit ==
    /\ phase = "running"
    /\ phase' = "done"
    /\ exitOutcome' = "normal"
    /\ localPgAlive' = FALSE
    /\ grandchildAlive' = FALSE
    /\ wslPgAlive' = FALSE
    /\ colabSessionActive' = FALSE
    /\ spillExists' = FALSE
    /\ spillCleaned' = TRUE
    /\ wslWatcherDone' = (procMode = "wsl")
    /\ goAlive' = FALSE
    /\ UNCHANGED <<osKind, procMode, isColab, clock, rootJobAttached, preJobAllocated,
                  childJobAttached, stdinEOF, wslTermSent, colabFallbackCalled>>

\* Context cancellation during execution.
CancelCtx ==
    /\ phase = "running"
    /\ exitOutcome' = "canceled"
    /\ IF procMode = "local"
       THEN /\ phase' = "done"
            /\ localPgAlive' = FALSE
            /\ grandchildAlive' = FALSE
            /\ spillExists' = FALSE
            /\ spillCleaned' = TRUE
            /\ goAlive' = FALSE
            /\ UNCHANGED <<stdinEOF, wslTermSent>>
       ELSE /\ phase' = "canceling"
            /\ stdinEOF' = (procMode = "wsl")
            /\ UNCHANGED <<localPgAlive, grandchildAlive, spillExists, spillCleaned,
                          goAlive, wslTermSent>>
    /\ UNCHANGED <<osKind, procMode, isColab, clock, rootJobAttached, preJobAllocated,
                  childJobAttached, wslPgAlive, wslWatcherDone, colabSessionActive,
                  colabFallbackCalled>>

\* Cockpit process crashes unexpectedly on Windows (before or after AttachJobObject).
\* Windows root Job Object (KILL_ON_JOB_CLOSE) immediately terminates localPgAlive and grandchildAlive;
\* stdin closes so wsl_supervisor.py receives EOF if running in WSL mode.
CockpitCrash ==
    /\ osKind = "windows"
    /\ phase \in {"started", "running"}
    /\ phase' = "crashed"
    /\ exitOutcome' = "crashed"
    /\ goAlive' = FALSE
    /\ IF rootJobAttached
       THEN /\ localPgAlive' = FALSE
            /\ grandchildAlive' = FALSE
       ELSE UNCHANGED <<localPgAlive, grandchildAlive>>
    /\ stdinEOF' = (procMode = "wsl")
    /\ UNCHANGED <<osKind, procMode, isColab, clock, rootJobAttached, preJobAllocated,
                  childJobAttached, wslPgAlive, wslTermSent, wslWatcherDone,
                  spillExists, spillCleaned, colabSessionActive, colabFallbackCalled>>

\* wsl_supervisor.py stdin EOF watchdog sends SIGTERM to WSL process group (EX-B4.1).
\* Removing this action (M-TLA-3) causes NoOrphanedProcessGroup violation on CancelCtx/CockpitCrash.
WSLReceiveEOFAndSIGTERM ==
    /\ procMode = "wsl"
    /\ stdinEOF
    /\ ~wslTermSent
    /\ wslPgAlive
    /\ wslTermSent' = TRUE
    /\ UNCHANGED <<osKind, procMode, isColab, clock, phase, exitOutcome,
                  rootJobAttached, preJobAllocated, childJobAttached, localPgAlive,
                  grandchildAlive, wslPgAlive, stdinEOF, wslWatcherDone,
                  spillExists, spillCleaned, colabSessionActive, colabFallbackCalled, goAlive>>

\* Cooperative Colab teardown completes within teardownTimeout (30s < 35s grace).
ColabCooperativeTeardown ==
    /\ isColab
    /\ colabSessionActive
    /\ ((procMode = "colab_coop" /\ phase = "canceling") \/ (procMode = "wsl" /\ wslTermSent))
    /\ clock < InnerGrace
    /\ colabSessionActive' = FALSE
    /\ UNCHANGED <<osKind, procMode, isColab, clock, phase, exitOutcome,
                  rootJobAttached, preJobAllocated, childJobAttached, localPgAlive,
                  grandchildAlive, wslPgAlive, stdinEOF, wslTermSent, wslWatcherDone,
                  spillExists, spillCleaned, colabFallbackCalled, goAlive>>

\* Target exits gracefully upon SIGTERM/SIGINT/CTRL_BREAK_EVENT before SIGKILL deadline.
TargetGracefulExit ==
    /\ ((procMode = "wsl" /\ wslTermSent /\ wslPgAlive) \/ (procMode = "colab_coop" /\ phase = "canceling"))
    /\ ~colabSessionActive
    /\ clock < InnerGrace
    /\ localPgAlive' = FALSE
    /\ grandchildAlive' = FALSE
    /\ wslPgAlive' = FALSE
    /\ spillExists' = FALSE
    /\ spillCleaned' = TRUE
    /\ wslWatcherDone' = (procMode = "wsl")
    /\ IF phase = "canceling"
       THEN /\ phase' = "done"
            /\ goAlive' = FALSE
       ELSE UNCHANGED <<phase, goAlive>>
    /\ UNCHANGED <<osKind, procMode, isColab, clock, exitOutcome, rootJobAttached,
                  preJobAllocated, childJobAttached, stdinEOF, wslTermSent,
                  colabSessionActive, colabFallbackCalled>>

\* Logical clock advances across milestones t0 -> innerGrace -> outerGrace.
\* Unlike the naive model, colabSessionActive does NOT block the clock: if cooperative
\* teardown misses InnerGrace, escalation + ColabFallbackStop must still guarantee cleanup.
\* In wsl mode, after WSLEscalateSIGKILL kills wslPgAlive at InnerGrace, wsl.exe (localPgAlive)
\* may either exit promptly (WSLWrapperNormalExit) or hang until GoOuterTimeoutKill at OuterGrace.
AdvanceClock ==
    /\ (phase = "canceling" \/ (phase = "crashed" /\ procMode = "wsl" /\ wslPgAlive))
    /\ (procMode = "wsl" /\ stdinEOF) => wslTermSent
    /\ LET nextClock ==
               IF clock = 0 /\ InnerGrace > 0 THEN InnerGrace
               ELSE IF clock = InnerGrace /\ OuterGrace > InnerGrace /\ ~(procMode = "wsl" /\ wslTermSent /\ wslPgAlive)
               THEN OuterGrace
               ELSE clock
       IN
       /\ nextClock # clock
       /\ clock' = nextClock
    /\ UNCHANGED <<osKind, procMode, isColab, phase, exitOutcome, rootJobAttached,
                  preJobAllocated, childJobAttached, localPgAlive, grandchildAlive,
                  wslPgAlive, stdinEOF, wslTermSent, wslWatcherDone, spillExists,
                  spillCleaned, colabSessionActive, colabFallbackCalled, goAlive>>

\* wsl_supervisor.py escalates to SIGKILL at innerGrace (5s or 35s) and runs safe_cleanup
\* BEFORE Go outerGrace (8s or 38s) expires (EX-B4.1 / EX-B4.2 / EX-B5.2).
\* Leaves localPgAlive (wsl.exe wrapper) to either exit normally or be reaped by GoOuterTimeoutKill.
WSLEscalateSIGKILL ==
    /\ procMode = "wsl"
    /\ wslTermSent
    /\ wslPgAlive
    /\ clock = InnerGrace
    /\ wslPgAlive' = FALSE
    /\ spillExists' = FALSE
    /\ spillCleaned' = TRUE
    /\ wslWatcherDone' = TRUE
    /\ UNCHANGED <<osKind, procMode, isColab, clock, phase, exitOutcome,
                  rootJobAttached, preJobAllocated, childJobAttached, localPgAlive,
                  grandchildAlive, stdinEOF, wslTermSent, colabSessionActive,
                  colabFallbackCalled, goAlive>>

\* Normal exit of wsl.exe wrapper after wsl_supervisor.py finishes cleanup.
WSLWrapperNormalExit ==
    /\ procMode = "wsl"
    /\ phase = "canceling"
    /\ wslWatcherDone
    /\ ~wslPgAlive
    /\ localPgAlive
    /\ localPgAlive' = FALSE
    /\ grandchildAlive' = FALSE
    /\ IF colabSessionActive
       THEN /\ phase' = "fallback_stop"
            /\ UNCHANGED goAlive
       ELSE /\ phase' = "done"
            /\ goAlive' = FALSE
    /\ UNCHANGED <<osKind, procMode, isColab, clock, exitOutcome, rootJobAttached,
                  preJobAllocated, childJobAttached, wslPgAlive, stdinEOF,
                  wslTermSent, wslWatcherDone, spillExists, spillCleaned,
                  colabSessionActive, colabFallbackCalled>>

\* Go awaitProcessWithCancel outerGrace timer expires -> jobTerminate() + cmd.Process.Kill().
\* Reachable in both colab_coop mode and wsl mode (when wsl.exe lags past InnerGrace).
GoOuterTimeoutKill ==
    /\ phase = "canceling"
    /\ clock = OuterGrace
    /\ goAlive
    /\ localPgAlive' = FALSE
    /\ grandchildAlive' = FALSE
    /\ spillExists' = FALSE
    /\ spillCleaned' = TRUE
    /\ IF colabSessionActive
       THEN /\ phase' = "fallback_stop"
            /\ UNCHANGED goAlive
       ELSE /\ phase' = "done"
            /\ goAlive' = FALSE
    \* Note: wslPgAlive is NOT killed by Windows Process.Kill if wsl_supervisor ignored stdin EOF.
    /\ UNCHANGED <<osKind, procMode, isColab, clock, exitOutcome, rootJobAttached,
                  preJobAllocated, childJobAttached, wslPgAlive, stdinEOF,
                  wslTermSent, wslWatcherDone, colabSessionActive, colabFallbackCalled>>

\* Fallback ColabStop safety net (Cockpit/internal/adapters/colab.go:536-540) invoked by Go
\* when cooperative teardown timed out or process was killed with an active Colab session.
ColabFallbackStop ==
    /\ phase = "fallback_stop"
    /\ colabSessionActive
    /\ goAlive
    /\ colabSessionActive' = FALSE
    /\ colabFallbackCalled' = TRUE
    /\ phase' = "done"
    /\ goAlive' = FALSE
    /\ UNCHANGED <<osKind, procMode, isColab, clock, exitOutcome, rootJobAttached,
                  preJobAllocated, childJobAttached, localPgAlive, grandchildAlive,
                  wslPgAlive, stdinEOF, wslTermSent, wslWatcherDone, spillExists,
                  spillCleaned>>

StutterWhenAllDone ==
    /\ AllDone
    /\ UNCHANGED vars

Next ==
    \/ InitRootSupervision
    \/ PreallocateAndStart
    \/ SpawnGrandchild
    \/ AttachJobObject
    \/ NormalExit
    \/ CancelCtx
    \/ CockpitCrash
    \/ WSLReceiveEOFAndSIGTERM
    \/ ColabCooperativeTeardown
    \/ TargetGracefulExit
    \/ AdvanceClock
    \/ WSLEscalateSIGKILL
    \/ WSLWrapperNormalExit
    \/ GoOuterTimeoutKill
    \/ ColabFallbackStop
    \/ StutterWhenAllDone

Spec == Init /\ [][Next]_vars /\ WF_vars(Next)

\* ---------------------------------------------------------------------------
\* Safety Invariants
\* ---------------------------------------------------------------------------

NoOrphanedProcessGroup ==
    /\ (phase = "done" /\ ~goAlive) => (~localPgAlive /\ ~grandchildAlive /\ ~wslPgAlive)
    /\ (phase = "crashed" /\ osKind = "windows") => (~localPgAlive /\ ~grandchildAlive)

SpillDirCleanedOnNormalOrCancelExit ==
    (phase = "done" /\ exitOutcome \in {"normal", "canceled"}) => (~spillExists /\ spillCleaned)

ColabSessionBoundedLeakFree ==
    (phase = "done" /\ exitOutcome \in {"normal", "canceled"}) => ~colabSessionActive

Safety ==
    /\ TypeOK
    /\ NoOrphanedProcessGroup
    /\ SpillDirCleanedOnNormalOrCancelExit
    /\ ColabSessionBoundedLeakFree

\* ---------------------------------------------------------------------------
\* Temporal Liveness Properties
\* ---------------------------------------------------------------------------

EventuallyAllTerminated ==
    <>(AllDone /\ ~localPgAlive /\ ~grandchildAlive /\ ~wslPgAlive)

EventuallySpillCleanedOnNormalOrCancel ==
    (exitOutcome \in {"normal", "canceled"}) => <>(~spillExists /\ spillCleaned)

====
