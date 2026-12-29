---- MODULE GCController ----
EXTENDS Integers, FiniteSets, TLC

CONSTANTS
    Controllers,    \* Set of controller instances, e.g. {"c1", "c2", "c3"}
    Goroutines,     \* Set of goroutine IDs, e.g. {"g1", "g2", "g3"} or {"g1", "g2"}
    Owner,          \* Function [Goroutines -> Controllers]
    Modes,          \* {"auto", "aggressive"}
    Sizes,          \* {1, 2} (abstract calculation sizes for SafeLimit monotonicity)
    AllowShare      \* FALSE for safe single-goroutine-per-instance, TRUE for SharedBug

ASSUME
    /\ Controllers # {}
    /\ Goroutines # {}
    /\ \A g \in Goroutines : Owner[g] \in Controllers
    /\ Modes = {"auto", "aggressive"}
    /\ Sizes = {1, 2}
    /\ AllowShare \in BOOLEAN
    /\ (~AllowShare) => (\A g1, g2 \in Goroutines : g1 # g2 => Owner[g1] # Owner[g2])

OwnerSafe == ("g1" :> "c1" @@ "g2" :> "c2" @@ "g3" :> "c3")
OwnerShared == ("g1" :> "c1" @@ "g2" :> "c1")

VARIABLES
    begun,              \* [Controllers -> BOOLEAN] atomic.Bool gc.begun
    pc,                 \* [Goroutines -> {"idle", "begin_crit", "active", "panic_defer", "end_crit", "deferred_gc", "done"}]
    ctrlMode,           \* [Controllers -> Modes]
    ctrlSize,           \* [Controllers -> Sizes]
    userLimit,          \* BOOLEAN: TRUE if user supplied GOMEMLIMIT before first Begin
    gcActiveDepth,      \* 0..Cardinality(Goroutines)
    gcSavedPercent,     \* {0, -1, 100} (0 = unset, 100 = default GOGC, -1 = disabled)
    gcSavedMemLimit,    \* {"unset", "none", "user"}
    gcAppliedLimit,     \* 0..2
    gcAggressivePending,\* BOOLEAN
    gogc,               \* {-1, 100}
    memLimit,           \* {"none", "user", "safe_1", "safe_2"}
    deferredGCCount,    \* 0..Cardinality(Goroutines)
    aggressiveEverRan   \* BOOLEAN: tracks if any aggressive controller completed BeginCritical

vars == <<begun, pc, ctrlMode, ctrlSize, userLimit, gcActiveDepth,
          gcSavedPercent, gcSavedMemLimit, gcAppliedLimit,
          gcAggressivePending, gogc, memLimit, deferredGCCount,
          aggressiveEverRan>>

ActiveControllers == {c \in Controllers : begun[c]}

AllDone == \A g \in Goroutines : pc[g] = "done"

TypeOK ==
    /\ begun \in [Controllers -> BOOLEAN]
    /\ pc \in [Goroutines -> {"idle", "begin_crit", "active", "panic_defer", "end_crit", "deferred_gc", "done"}]
    /\ ctrlMode \in [Controllers -> Modes]
    /\ ctrlSize \in [Controllers -> Sizes]
    /\ userLimit \in BOOLEAN
    /\ gcActiveDepth \in 0..Cardinality(Goroutines)
    /\ gcSavedPercent \in {0, -1, 100}
    /\ gcSavedMemLimit \in {"unset", "none", "user"}
    /\ gcAppliedLimit \in 0..2
    /\ gcAggressivePending \in BOOLEAN
    /\ gogc \in {-1, 100}
    /\ memLimit \in {"none", "user", "safe_1", "safe_2"}
    /\ deferredGCCount \in 0..Cardinality(Goroutines)
    /\ aggressiveEverRan \in BOOLEAN

Init ==
    /\ begun = [c \in Controllers |-> FALSE]
    /\ pc = [g \in Goroutines |-> "idle"]
    /\ ctrlMode \in [Controllers -> Modes]
    /\ ctrlSize \in [Controllers -> Sizes]
    /\ userLimit \in {TRUE, FALSE}
    /\ gcActiveDepth = 0
    /\ gcSavedPercent = 0
    /\ gcSavedMemLimit = "unset"
    /\ gcAppliedLimit = 0
    /\ gcAggressivePending = FALSE
    /\ gogc = 100
    /\ memLimit = IF userLimit THEN "user" ELSE "none"
    /\ deferredGCCount = 0
    /\ aggressiveEverRan = FALSE

\* Step 1 of Begin(): atomic CAS gc.begun.CompareAndSwap(false, true) outside gcGlobalMu.
BeginCAS(g) ==
    LET c == Owner[g] IN
    /\ pc[g] = "idle"
    /\ IF begun[c]
       THEN /\ pc' = [pc EXCEPT ![g] = "done"]
            /\ UNCHANGED <<begun, ctrlMode, ctrlSize, userLimit, gcActiveDepth,
                          gcSavedPercent, gcSavedMemLimit, gcAppliedLimit,
                          gcAggressivePending, gogc, memLimit, deferredGCCount,
                          aggressiveEverRan>>
       ELSE /\ begun' = [begun EXCEPT ![c] = TRUE]
            /\ pc' = [pc EXCEPT ![g] = "begin_crit"]
            /\ UNCHANGED <<ctrlMode, ctrlSize, userLimit, gcActiveDepth,
                          gcSavedPercent, gcSavedMemLimit, gcAppliedLimit,
                          gcAggressivePending, gogc, memLimit, deferredGCCount,
                          aggressiveEverRan>>

\* Step 2 of Begin(): critical section under gcGlobalMu.
BeginCritical(g) ==
    LET c == Owner[g]
        s == ctrlSize[c]
        m == ctrlMode[c]
        curSavedLimit == IF gcActiveDepth = 0
                         THEN (IF memLimit = "user" THEN "user" ELSE "none")
                         ELSE gcSavedMemLimit
        curApplied == IF gcActiveDepth = 0 THEN 0 ELSE gcAppliedLimit
        newApplied == IF curSavedLimit = "none" /\ s > curApplied THEN s ELSE curApplied
        newMemLimit == IF curSavedLimit = "none" /\ s > curApplied
                       THEN (IF s = 1 THEN "safe_1" ELSE "safe_2")
                       ELSE memLimit
    IN
    /\ pc[g] = "begin_crit"
    /\ IF gcActiveDepth = 0
       THEN /\ gcSavedPercent' = gogc
            /\ gcSavedMemLimit' = curSavedLimit
            /\ gogc' = -1
            /\ gcAggressivePending' = (m = "aggressive")
       ELSE /\ UNCHANGED <<gcSavedPercent, gcSavedMemLimit, gogc>>
            /\ gcAggressivePending' = (gcAggressivePending \/ (m = "aggressive"))
    /\ gcAppliedLimit' = newApplied
    /\ memLimit' = newMemLimit
    /\ gcActiveDepth' = gcActiveDepth + 1
    /\ aggressiveEverRan' = (aggressiveEverRan \/ (m = "aggressive"))
    /\ pc' = [pc EXCEPT ![g] = "active"]
    /\ UNCHANGED <<begun, ctrlMode, ctrlSize, userLimit, deferredGCCount>>

\* WithGC panic path: fn() panics and deferred End() executes.
PanicAndDeferEnd(g) ==
    /\ pc[g] = "active"
    /\ pc' = [pc EXCEPT ![g] = "panic_defer"]
    /\ UNCHANGED <<begun, ctrlMode, ctrlSize, userLimit, gcActiveDepth,
                  gcSavedPercent, gcSavedMemLimit, gcAppliedLimit,
                  gcAggressivePending, gogc, memLimit, deferredGCCount,
                  aggressiveEverRan>>

\* Step 1 of End(): atomic CAS gc.begun.CompareAndSwap(true, false) outside gcGlobalMu.
\* In SharedBug mode, an idle sibling sharing the same controller can also call End().
EndCAS(g) ==
    LET c == Owner[g] IN
    /\ (pc[g] \in {"active", "panic_defer"} \/ (AllowShare /\ pc[g] = "idle"))
    /\ IF ~begun[c]
       THEN /\ pc' = [pc EXCEPT ![g] = "done"]
            /\ UNCHANGED <<begun, ctrlMode, ctrlSize, userLimit, gcActiveDepth,
                          gcSavedPercent, gcSavedMemLimit, gcAppliedLimit,
                          gcAggressivePending, gogc, memLimit, deferredGCCount,
                          aggressiveEverRan>>
       ELSE /\ begun' = [begun EXCEPT ![c] = FALSE]
            /\ pc' = [pc EXCEPT ![g] = "end_crit"]
            /\ UNCHANGED <<ctrlMode, ctrlSize, userLimit, gcActiveDepth,
                          gcSavedPercent, gcSavedMemLimit, gcAppliedLimit,
                          gcAggressivePending, gogc, memLimit, deferredGCCount,
                          aggressiveEverRan>>

\* Step 2 of End(): critical section under gcGlobalMu.
EndCritical(g) ==
    /\ pc[g] = "end_crit"
    /\ IF gcActiveDepth > 0
       THEN LET newDepth == gcActiveDepth - 1
                isLast == (newDepth = 0)
            IN
            /\ gcActiveDepth' = newDepth
            /\ IF isLast
               THEN /\ gogc' = gcSavedPercent
                    /\ memLimit' = gcSavedMemLimit
                    /\ gcAppliedLimit' = 0
                    /\ gcAggressivePending' = FALSE
                    /\ pc' = [pc EXCEPT ![g] = IF gcAggressivePending THEN "deferred_gc" ELSE "done"]
               ELSE /\ UNCHANGED <<gogc, memLimit, gcAppliedLimit, gcAggressivePending>>
                    /\ pc' = [pc EXCEPT ![g] = "done"]
       ELSE /\ pc' = [pc EXCEPT ![g] = "done"]
            /\ UNCHANGED <<gcActiveDepth, gogc, memLimit, gcAppliedLimit, gcAggressivePending>>
    /\ UNCHANGED <<begun, ctrlMode, ctrlSize, userLimit, gcSavedPercent,
                  gcSavedMemLimit, deferredGCCount, aggressiveEverRan>>

\* Synchronous runtime.GC() executed outside gcGlobalMu when last exiting aggressive window.
RunDeferredGC(g) ==
    /\ pc[g] = "deferred_gc"
    /\ deferredGCCount' = deferredGCCount + 1
    /\ pc' = [pc EXCEPT ![g] = "done"]
    /\ UNCHANGED <<begun, ctrlMode, ctrlSize, userLimit, gcActiveDepth,
                  gcSavedPercent, gcSavedMemLimit, gcAppliedLimit,
                  gcAggressivePending, gogc, memLimit, aggressiveEverRan>>

\* Explicit terminal stuttering step (no -deadlock flag needed in TLC).
StutterWhenAllDone ==
    /\ AllDone
    /\ UNCHANGED vars

Next ==
    \/ (\E g \in Goroutines :
            \/ BeginCAS(g)
            \/ BeginCritical(g)
            \/ PanicAndDeferEnd(g)
            \/ EndCAS(g)
            \/ EndCritical(g)
            \/ RunDeferredGC(g))
    \/ StutterWhenAllDone

Spec == Init /\ [][Next]_vars /\ WF_vars(Next)

\* ---------------------------------------------------------------------------
\* Safety Invariants
\* ---------------------------------------------------------------------------

DepthMatchesActive ==
    gcActiveDepth =
        Cardinality({g \in Goroutines : pc[g] \in {"active", "panic_defer", "end_crit"}})

GCDisabledWhileActive ==
    (gcActiveDepth > 0) => (gogc = -1)

RestoredWhenIdle ==
    ((\A c \in Controllers : ~begun[c]) /\ (\A g \in Goroutines : pc[g] \notin {"begin_crit", "end_crit"}))
        => /\ gcActiveDepth = 0
           /\ gogc = 100
           /\ memLimit = (IF userLimit THEN "user" ELSE "none")

UserLimitPreserved ==
    userLimit => (memLimit = "user")

SafeLimitMonotonic ==
    /\ (~userLimit /\ gcActiveDepth > 0) =>
        (LET maxActiveSize ==
             IF \E g \in Goroutines : pc[g] \in {"active", "panic_defer", "end_crit"} /\ ctrlSize[Owner[g]] = 2
             THEN 2
             ELSE 1
         IN gcAppliedLimit >= maxActiveSize)
    /\ (memLimit = "safe_2") => (gcAppliedLimit = 2)

Safety ==
    /\ TypeOK
    /\ DepthMatchesActive
    /\ GCDisabledWhileActive
    /\ RestoredWhenIdle
    /\ UserLimitPreserved
    /\ SafeLimitMonotonic

\* ---------------------------------------------------------------------------
\* Temporal Liveness Properties
\* ---------------------------------------------------------------------------

EventuallyRestored ==
    <>(AllDone /\ gcActiveDepth = 0 /\ gogc = 100 /\ memLimit = (IF userLimit THEN "user" ELSE "none"))

AggressiveTriggersDeferredGC ==
    (aggressiveEverRan => <>(deferredGCCount > 0))

====
