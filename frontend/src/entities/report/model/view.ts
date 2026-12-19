import { awaitView, optionValues, type ViewReply, requestOptions } from '../api/viewStatus';

let tail = Promise.resolve();

export function enqueueView<T>(
  id: string,
  signal: AbortSignal,
  parse: (data: unknown) => T,
  start: () => Promise<ViewReply>,
) {
  const task = tail.then(async () => {
    signal.throwIfAborted();
    const data = await awaitView(id, signal, await start());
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
