import { REPORT_AUTO_BAN_THRESHOLD, REPORT_AUTO_DEMOTE_THRESHOLD } from '../personnel/service.js';

export const mornevenRuntimePolicy = {
  version: '2026-12-11.1',
  rules: [
    {
      id: 'human-authorship',
      rule: 'Materi buatan AI hanya boleh digunakan sebagai placeholder. Tandai sumber AI dengan jelas dan jangan menyatakan bahwa OP membuatnya.',
      consequence: 'Komentar, like, dislike, dan star hanya tersedia pada versi konten yang telah diverifikasi sebagai karya asli OP.'
    },
    {
      id: 'personnel-discipline',
      rule: 'Laporan pelanggaran personel diperiksa oleh moderator yang berwenang. Agen tidak memutuskan atau menjatuhkan sanksi.',
      consequence: `Pada jalur otomatis, ${REPORT_AUTO_DEMOTE_THRESHOLD} laporan terkonfirmasi dapat menurunkan satu PL dan ${REPORT_AUTO_BAN_THRESHOLD} dapat memicu ban. Moderator dapat menetapkan tindakan sesuai wewenangnya.`
    }
  ]
};
