export as namespace echarts;
export function init(element: HTMLElement): {
  setOption(options: object): void;
  resize(): void;
  dispose(): void;
};
