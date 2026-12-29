import {
  Bookmark, Box, Boxes, Clock, FileText, Globe, History, Keyboard, MessageSquare, Route, Search, Star, TriangleAlert,
  Waypoints, Workflow, Zap, type LucideIcon,
} from 'lucide-react';
import type { PaletteGroupId } from '@/lib/palette/groups';

// Sonuç türünün simgesi: satırlar başlık okunmadan ayrılır.
export const GROUP_ICONS: Record<PaletteGroupId, LucideIcon> = {
  history: History, pinned: Star, recent: Clock, trace: Waypoints, actions: Zap, services: Boxes, endpoints: Route,
  operations: Workflow, external: Globe, pages: FileText, identity: TriangleAlert, search: Search, views: Bookmark,
  pods: Box, shortcuts: Keyboard, ask: MessageSquare, range: Clock,
};
