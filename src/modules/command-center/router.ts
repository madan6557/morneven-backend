import { EntityType, ProjectStatus } from '@prisma/client';
import { Router } from 'express';
import { auth } from '../../middleware/auth.js';
import { prisma } from '../../config/prisma.js';
import { ok } from '../../utils/response.js';
import { publicAuthor, serializeGalleryItem, serializeLoreItem, serializeNewsItem, serializeProject } from '../../utils/serializers.js';
import { forReader } from '../../utils/restricted-lore.js';
import { defaultCommandCenterSettings, ensureActiveCommandCenterPreset } from '../settings/preset-service.js';

export const commandCenterRouter = Router();

const defaultSettings = defaultCommandCenterSettings;

const mergeSettings = (settings?: Record<string, unknown> | null) => ({
  ...defaultSettings,
  ...(settings ?? {}),
  itemLimits: {
    ...defaultSettings.itemLimits,
    ...((settings?.itemLimits as Record<string, number> | undefined) ?? {})
  },
  manualSelections: {
    ...defaultSettings.manualSelections,
    ...((settings?.manualSelections as Record<string, string[]> | undefined) ?? {})
  }
});

const inManualOrder = <T extends { id: string }>(items: T[], ids: string[]) => {
  const index = new Map(ids.map((id, i) => [id, i]));
  return items.sort((a, b) => (index.get(a.id) ?? 1e9) - (index.get(b.id) ?? 1e9));
};

commandCenterRouter.get('/', auth, async (req, res) => {
  const rawSettings = await ensureActiveCommandCenterPreset('system');
  const settings = mergeSettings(rawSettings as Record<string, unknown> | null);

  const { manualSelections: manual, itemLimits: limits } = settings;
  const loadProjects = async () => {
    if (!settings.showProjects) return [];
    const selected = manual.projects.length > 0;
    const rows = await prisma.project.findMany({
      where: { archived: false, id: selected ? { in: manual.projects } : undefined },
      include: { patches: true }, orderBy: selected ? undefined : { updatedAt: 'desc' },
      take: selected ? undefined : limits.projects
    });
    return (selected ? inManualOrder(rows, manual.projects) : rows).map((row) => forReader(serializeProject(row), req.user!.level));
  };
  const loadNews = async () => {
    if (!settings.showNews) return [];
    const selected = manual.news.length > 0;
    const rows = await prisma.news.findMany({
      where: selected ? { id: { in: manual.news } } : undefined,
      include: { attachments: true }, orderBy: selected ? undefined : { publishDate: 'desc' },
      take: selected ? undefined : limits.news
    });
    return (selected ? inManualOrder(rows, manual.news) : rows).map(serializeNewsItem);
  };
  const loadGallery = async () => {
    if (!settings.showGallery) return [];
    const selected = manual.gallery.length > 0;
    const rows = await prisma.galleryItem.findMany({
      where: selected ? { id: { in: manual.gallery } } : undefined,
      include: { tags: true, uploader: publicAuthor }, orderBy: selected ? undefined : { uploadDate: 'desc' },
      take: selected ? undefined : limits.gallery
    });
    return (selected ? inManualOrder(rows, manual.gallery) : rows).map(item => serializeGalleryItem(item));
  };
  const loadLoreSection = async (enabled: boolean, ids: string[], take: number, category: EntityType) => {
    if (!enabled) return [];
    const rows = await prisma.loreItem.findMany({
      where: { category, id: ids.length ? { in: ids } : undefined },
      orderBy: ids.length ? undefined : { name: 'asc' }, take: ids.length ? undefined : take
    });
    return ids.length ? inManualOrder(rows, ids) : rows;
  };

  const [totalProjects, activeProjects, totalLore, totalGallery, projects, news, gallery, characters, places, technology] = await Promise.all([
    prisma.project.count(), prisma.project.count({ where: { status: ProjectStatus.OnProgress } }),
    prisma.loreItem.count(), prisma.galleryItem.count(), loadProjects(), loadNews(), loadGallery(),
    loadLoreSection(settings.showCharacters, manual.characters, limits.characters, EntityType.character),
    loadLoreSection(settings.showPlaces, manual.places, limits.places, EntityType.place),
    loadLoreSection(settings.showTechnology, manual.technology, limits.technology, EntityType.technology)
  ]);

  const selectedLore = [...characters, ...places, ...technology];
  const docs = selectedLore.length ? await prisma.entityDoc.findMany({
    where: { OR: selectedLore.map(item => ({ entityId: item.id, entityType: item.category })) }
  }) : [];
  const docsByEntity = new Map<string, typeof docs>();
  for (const doc of docs) {
    const group = docsByEntity.get(doc.entityId);
    if (group) group.push(doc);
    else docsByEntity.set(doc.entityId, [doc]);
  }
  const withDocs = (item: typeof selectedLore[number]) =>
    forReader(serializeLoreItem(item, docsByEntity.get(item.id) ?? []), req.user!.level);
  return ok(res, {
    settings,
    stats: { totalProjects, activeProjects, totalLore, totalGallery },
    sections: { projects, news, characters: characters.map(withDocs), places: places.map(withDocs), technology: technology.map(withDocs), gallery }
  });
});
