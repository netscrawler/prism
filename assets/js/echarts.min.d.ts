export as namespace echarts;
export function init(element: HTMLElement): {
  setOption(options: object): void;
  on(event: 'click', handler: (data: { seriesIndex: number; dataIndex: number }) => void): void;
  resize(): void;
  dispose(): void;
};
