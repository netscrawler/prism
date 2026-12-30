import type { ParameterDraft } from '../../../features/report-parameters';
import type { ReportOutputViewer } from '../../../shared/api';

export function deliveryFormats(outputs: ReportOutputViewer[], nodes: string[]) {
  const formats = new Set(
    outputs.filter((o) => nodes.includes(o.node_id)).flatMap((o) => o.formats),
  );
  return { formats, telegram: [...formats].some((format) => format !== 'html') };
}

export type DeliveryReturn = {
  revision: string;
  nodes: string[];
  input?: Partial<ParameterDraft>;
  useDefaults: boolean;
};
