import {
  awaitView,
  optionValues,
  liveResult,
  type ViewReply,
  type OnWait,
  requestLive,
  requestOptions,
} from '../api/viewStatus';

let tail = Promise.resolve();

function enqueueView<T>(
  id: string,
  signal: AbortSignal,
  parse: (data: unknown) => T,
  start: () => Promise<ViewReply> | { wait: string },
  onWait?: OnWait,
) {
  const task = tail.then(async () => {
    signal.throwIfAborted();
    const data = await awaitView(id, signal, await start(), onWait);
    signal.throwIfAborted();
    return parse(data);
  });
  tail = task.then(
    () => {},
    () => {},
  );
  return task;
}

export function loadOptions(id: string, name: string, signal: AbortSignal) {
  return enqueueView(id, signal, optionValues, () => requestOptions(id, name, signal));
}

export function loadLive(
  id: string,
  node: string,
  json: string,
  signal: AbortSignal,
  onWait: OnWait,
  wait?: string,
) {
  return enqueueView(
    id,
    signal,
    liveResult,
    () => (wait === undefined ? requestLive(id, node, json, signal) : { wait }),
    onWait,
  );
}
