// The model behind the vacancy report's figures and the benchmark plots in its
// diff. sample-reports.ts also puts it into the report's own script.

// Milliseconds from the broker receiving a send to its ack, for 24 sends.
// The first is the median, and the order makes replay 0 a typical request.
const acks = [6.6, 7.2, 6.9, 6.2, 7.5, 7.1, 6.3, 7.9, 6.7, 6.4, 18.6, 14.2, 12.4, 9.4, 6, 5.8, 5.9, 8.1, 5.7, 6, 5.6, 8.8, 6.1, 6.2];
const linger = 5;
const handOff = 0.1;

// One request's spans. Replay i starts at another ack, so replays differ.
function trace(families, batched, i = 0) {
  const query = { lane: "MySQL", start: 0.8, end: 6.6 };
  const ack = (k) => acks[(i + k) % acks.length];
  const sends = [];
  let at = query.end + 0.2;
  for (let k = 0; k < families; k++) {
    sends.push({ lane: "Kafka", start: at, end: at + linger + ack(k) });
    at = batched ? at + handOff : sends[k].end + handOff;
  }
  const spans = [query, ...sends];
  if (batched) {
    const acked = sends.at(-1).start + ack(0);
    sends.forEach((send) => (send.end = acked));
    spans.push({ lane: "Redis", start: acked + 0.2, end: acked + 0.9 });
  }
  // Walk back from the response: of the spans that ended last, the one that
  // began first is what it waited for.
  const total = spans.at(-1).end + 0.6;
  for (let cursor = total; ;) {
    const done = spans.filter((span) => span.end <= cursor);
    const last = done.find((span) => span.end === Math.max(...done.map(({ end }) => end)));
    if (!last) {
      break;
    }
    last.critical = true;
    cursor = last.start;
  }
  return { spans, sends, total };
}
const replays = (families, batched) => acks.map((_, i) => trace(families, batched, i).total);

export default replays;
