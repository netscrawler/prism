import {
  awaitView,
  optionValues,
  viewResult,
  type ViewReply,
  type OnWait,
  requestView,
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

export function loadView(
  id: string,
  node: string,
  json: string,
  signal: AbortSignal,
  onWait: OnWait,
  wait?: string,
  outputRevision?: string,
) {
  return enqueueView(
    id,
    signal,
    (data) => viewResult(data, outputRevision !== undefined),
    () => (wait === undefined ? requestView(id, node, json, signal, outputRevision) : { wait }),
    onWait,
  );
}
