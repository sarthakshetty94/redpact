import type { FileChange } from "@/api/generated/git";
import type { Tree } from "./navigation";
import { latencyPlot } from "./sample-reports/latency-plot";

// One small Kotlin backend, a daycare waitlist, told the same way in every
// sample: the inbox rows, the reports, the diffs, the runs and the Git graph.

// feat/vacancy-alerts: opening seats sends its notices as one Kafka batch.
// How main notifies families: each send waits for its ack.
export const vacancyAlerts = [
  "package com.example.channel.waitlist",
  "",
  "import com.example.channel.messaging.VacancyNotice",
  "import java.util.concurrent.Future",
  "",
  "/** Opens seats at a daycare and tells the families at the front of its waitlist. */",
  "class VacancyAlerts(",
  "    private val waitlist: Waitlist,",
  "    private val send: (VacancyNotice) -> Future<*>,",
  ") {",
  "    fun open(daycareId: Long, seats: Int): List<Long> {",
  "        val families = waitlist.openSeats(seats)",
  "        families.forEach {",
  '            send(VacancyNotice(daycareId.toString(), "seat-for-$it", "ko")).get()',
  "        }",
  "        return families",
  "    }",
  "}",
];
export const vacancyChanges: FileChange[] = [
  {
    path: "docs/benchmarks/notify-latency.webp",
    status: "modified",
    old: null,
    new: null,
    oldImage: latencyPlot(false),
    newImage: latencyPlot(true),
  },
  {
    path: "src/main/resources/templates/status.html",
    status: "modified",
    old: ['<section class="card">', "  <b>You are on the waitlist</b>", "  <p>We will call you when a seat opens.</p>", "</section>"],
    new: [
      '<section class="card">',
      '  <p class="place" th:text="${#messages.msg(\'place.\' + place)}">2nd in line</p>',
      "  <p>We will send you a notice when a seat opens.</p>",
      "</section>",
    ],
  },
  {
    path: "src/main/kotlin/waitlist/VacancyAlerts.kt",
    status: "modified",
    old: vacancyAlerts,
    new: [
      ...vacancyAlerts.slice(0, 8),
      "    private val send: (VacancyNotice) -> Future<*>,",
      "    private val flush: () -> Unit,",
      "    private val forget: (Long) -> Unit,",
      ") {",
      "    fun open(daycareId: Long, seats: Int): List<Long> {",
      "        val families = waitlist.openSeats(seats)",
      '        val acks = families.map { send(VacancyNotice(daycareId.toString(), "seat-for-$it", "ko")) }',
      "        // Sends the batch now instead of waiting out linger.ms.",
      "        flush()",
      "        acks.forEach { it.get() }",
      "        forget(daycareId)",
      "        return families",
      "    }",
      "}",
    ],
  },
  {
    path: "src/main/kotlin/waitlist/Waitlist.kt",
    status: "modified",
    old: ["    fun waiting(): List<Long> = users.toList()", "}"],
    new: [
      "    fun waiting(): List<Long> = users.toList()",
      "",
      "    /** The user's 1-based position, or null when they are not waiting. */",
      "    fun position(userId: Long): Int? = users.indexOf(userId).takeIf { it >= 0 }?.plus(1)",
      "}",
    ],
  },
  {
    path: "src/main/kotlin/storage/AvailabilityCache.kt",
    status: "modified",
    old: [
      "    fun read(daycareId: Long, load: () -> Availability): Availability {",
      '        val key = "availability:v2:$daycareId"',
      "        val cached = redis.get(key)",
      "        if (cached != null) {",
      "            val value = json.readTree(cached)",
      '            return Availability(value.required("seats").asInt(), value.required("waiting").asInt())',
      "        }",
      "        val value = load()",
      "        redis.set(key, json.writeValueAsString(value))",
      "        return value",
      "    }",
      "}",
    ],
    new: [
      "    fun read(daycareId: Long, load: () -> Availability): Availability {",
      "        val key = key(daycareId)",
      "        val cached = redis.get(key)",
      "        if (cached != null) {",
      "            val value = json.readTree(cached)",
      '            return Availability(value.required("seats").asInt(), value.required("waiting").asInt())',
      "        }",
      "        val value = load()",
      "        redis.set(key, json.writeValueAsString(value))",
      "        return value",
      "    }",
      "",
      "    /** Drops the cached counts so the next read sees the opened seats. */",
      "    fun forget(daycareId: Long) {",
      "        redis.del(key(daycareId))",
      "    }",
      "",
      '    private fun key(daycareId: Long) = "availability:v2:$daycareId"',
      "}",
    ],
  },
  {
    path: "src/test/kotlin/waitlist/VacancyAlertsTest.kt",
    status: "added",
    old: null,
    new: [
      "package com.example.channel.waitlist",
      "",
      "import com.example.channel.messaging.VacancyNotice",
      "import java.util.concurrent.CompletableFuture",
      "import kotlin.test.Test",
      "import kotlin.test.assertEquals",
      "",
      "class VacancyAlertsTest {",
      "    @Test",
      "    fun `sends every notice in join order before it waits for an ack`() {",
      "        val waitlist = Waitlist().apply { listOf(7L, 3L, 9L).forEach { join(it) } }",
      "        val sent = mutableListOf<String>()",
      "        val ack = CompletableFuture<Unit>()",
      "        val send = { notice: VacancyNotice -> ack.also { sent += notice.vacancy } }",
      "        // Nothing is acked until the flush, so waiting any earlier would hang.",
      "        val alerts = VacancyAlerts(waitlist, send, { ack.complete(Unit) }) {}",
      "",
      "        assertEquals(listOf(7L, 3L), alerts.open(daycareId = 12, seats = 2))",
      '        assertEquals(listOf("seat-for-7", "seat-for-3"), sent)',
      "    }",
      "}",
    ],
  },
  {
    path: "src/test/kotlin/waitlist/WaitlistTest.kt",
    status: "modified",
    old: ["        assertEquals(1, list.join(7))", "    }", "}"],
    new: [
      "        assertEquals(1, list.join(7))",
      "    }",
      "",
      "    @Test",
      "    fun `position counts from the front`() {",
      "        val list = Waitlist()",
      "        listOf(7L, 3L, 9L).forEach { list.join(it) }",
      "",
      "        assertEquals(2, list.position(3))",
      "        assertEquals(null, list.position(4))",
      "    }",
      "}",
    ],
  },
];

// fix/duplicate-signup: the cleanup join matches both copies of a signup, which
// is what the MySQL test trips over.
export const signupChanges: FileChange[] = [
  {
    path: "src/main/kotlin/storage/WaitlistDatabase.kt",
    status: "modified",
    old: ['            "INSERT INTO waitlist_entry (daycare_id, user_id) VALUES (?, ?)",'],
    new: ['            "INSERT IGNORE INTO waitlist_entry (daycare_id, user_id) VALUES (?, ?)",'],
  },
  {
    path: "src/main/resources/db/migration/V3__drop_legacy_signups.sql",
    status: "added",
    old: null,
    new: [
      "-- One row per family and daycare, so a retried signup is ignored on insert.",
      "DELETE later FROM waitlist_entry AS later",
      "JOIN waitlist_entry AS earlier",
      "  ON earlier.daycare_id = later.daycare_id",
      " AND earlier.user_id = later.user_id",
      " AND earlier.entry_id <> later.entry_id;",
      "",
      "ALTER TABLE waitlist_entry",
      "    ADD CONSTRAINT unique_signup UNIQUE (daycare_id, user_id);",
    ],
  },
];

// feat/wait-forecast: a linear model says how many weeks a family may wait.
export const forecastChanges: FileChange[] = [
  {
    path: "src/main/resources/forecast/weights.json",
    status: "added",
    old: null,
    new: [
      "{",
      '  "intercept": 11.22,',
      '  "placeInLine": 1.46,',
      '  "seatsOpenedIn90Days": -1.16,',
      '  "weeksToNextTerm": 0.29,',
      '  "siblingEnrolled": -4.87',
      "}",
    ],
  },
  {
    path: "src/main/kotlin/forecast/WaitForecast.kt",
    status: "added",
    old: null,
    new: [
      "package com.example.channel.forecast",
      "",
      "import kotlin.math.roundToInt",
      "",
      "/** Weeks a family is likely to wait, or null when the model is not reliable enough to say. */",
      "class WaitForecast(private val weights: Weights) {",
      "    fun weeks(family: WaitingFamily): Int? {",
      "        val weeks = weights.intercept +",
      "            weights.placeInLine * family.placeInLine +",
      "            weights.seatsOpenedIn90Days * family.seatsOpenedIn90Days +",
      "            weights.weeksToNextTerm * family.weeksToNextTerm +",
      "            if (family.siblingEnrolled) weights.siblingEnrolled else 0.0",
      "        return if (weeks > LONGEST_SHOWN) null else weeks.roundToInt().coerceAtLeast(1)",
      "    }",
      "",
      "    private companion object {",
      "        // Held-out error triples past this point.",
      "        const val LONGEST_SHOWN = 26",
      "    }",
      "}",
    ],
  },
  {
    path: "src/main/resources/templates/status.html",
    status: "modified",
    old: ['<section class="card">', "  <b>You are on the waitlist</b>", "  <p>We will call you when a seat opens.</p>", "</section>"],
    new: [
      '<section class="card">',
      "  <b>You are on the waitlist</b>",
      "  <p th:text=\"${weeks == null} ? 'More than 26 weeks' : 'About ' + ${weeks} + ' weeks'\">About 9 weeks</p>",
      "  <p>We will call you when a seat opens.</p>",
      "</section>",
    ],
  },
  {
    path: "src/test/kotlin/forecast/WaitForecastTest.kt",
    status: "added",
    old: null,
    new: [
      "package com.example.channel.forecast",
      "",
      "import kotlin.test.Test",
      "import kotlin.test.assertEquals",
      "",
      "class WaitForecastTest {",
      "    @Test",
      "    fun `gives weeks up to half a year and nothing past it`() {",
      '        val forecast = WaitForecast(Weights.load("/forecast/weights.json"))',
      "        val near = WaitingFamily(placeInLine = 5, seatsOpenedIn90Days = 10, weeksToNextTerm = 5, siblingEnrolled = false)",
      "",
      "        assertEquals(8, forecast.weeks(near))",
      "        assertEquals(null, forecast.weeks(near.copy(placeInLine = 24)))",
      "    }",
      "}",
    ],
  },
];

// fix/cache-expiry: cached seat counts used to stay until somebody deleted them.
export const cacheChanges: FileChange[] = [
  {
    path: "src/main/kotlin/storage/AvailabilityCache.kt",
    status: "modified",
    old: ["        redis.set(key, json.writeValueAsString(value))"],
    new: ["        redis.set(key, json.writeValueAsString(value), SetArgs().ex(60))"],
  },
];

// Counts lines the way the diff view pairs them: what the longest common run
// of lines leaves on each side.
export function stat({ path, old, new: next }: FileChange) {
  const before = old ?? [];
  const after = next ?? [];
  let row = Array<number>(after.length + 1).fill(0);
  for (const line of before) {
    const above = row;
    row = [0];
    after.forEach((other, j) => row.push(line === other ? above[j] + 1 : Math.max(above[j + 1], row[j])));
  }
  const common = row[after.length];
  return { path, insertions: after.length - common, deletions: before.length - common };
}
export function total(changes: FileChange[]) {
  const stats = changes.map(stat);
  return {
    changed: stats.length,
    insertions: stats.reduce((sum, file) => sum + file.insertions, 0),
    deletions: stats.reduce((sum, file) => sum + file.deletions, 0),
  };
}

export const paths = vacancyChanges.map((file) => file.path);
const common = { base: "main", report: null, run: null, repoId: "0", repo: "waitlist-api" };
const at = (id: string) => ({ ...common, checkoutId: id, path: "/work/waitlist-api/" + id });
export const rows: Tree[] = [
  {
    ...at("vacancy"),
    files: vacancyChanges.map(stat),
    report: { id: "vacancy", state: "review", submittedAt: "2026-12-15" },
    branch: "feat/vacancy-alerts",
    group: "needs_you",
    verdict: { state: "ready", reasons: [] },
  },
  {
    ...at("signup"),
    files: signupChanges.map(stat),
    report: { id: "signup", state: "review", submittedAt: "2026-12-15" },
    branch: "fix/duplicate-signup",
    group: "blocked",
    verdict: { state: "blocked", reasons: ["new_failures"] },
  },
  {
    ...at("forecast"),
    files: forecastChanges.map(stat),
    report: { id: "forecast", state: "review", submittedAt: "2026-12-14" },
    branch: "feat/wait-forecast",
    group: "needs_you",
    verdict: { state: "ready", reasons: [] },
  },
  { ...at("search"), branch: "feat/waitlist-search", group: "in_progress", verdict: null },
  { ...at("docs"), branch: "docs/local-setup", group: "unsubmitted", verdict: null },
  {
    ...at("expiry"),
    files: cacheChanges.map(stat),
    report: { id: "expiry", state: "pr_open", submittedAt: "2026-12-14" },
    branch: "fix/cache-expiry",
    group: "done",
    reasons: [{ kind: "pr_open" }],
    verdict: { state: "ready", reasons: [] },
  },
  { ...at("signup-api"), branch: "feat/signup-api", group: "done", reasons: [{ kind: "merged" }], verdict: null },
];
