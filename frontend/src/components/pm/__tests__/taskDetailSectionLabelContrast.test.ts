import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it } from 'vitest';

const __dirname = dirname(fileURLToPath(import.meta.url));

describe('task detail optional section labels', () => {
  it('shares sidebar headings with Support and keeps the existing overview label contrast', () => {
    const files = {
      checklist: readFileSync(resolve(__dirname, '../ChecklistItems.tsx'), 'utf8'),
      relationships: readFileSync(resolve(__dirname, '../TaskRelationshipsSection.tsx'), 'utf8'),
      externalLinks: readFileSync(resolve(__dirname, '../ExternalLinks.tsx'), 'utf8'),
      attachments: readFileSync(resolve(__dirname, '../Attachments.tsx'), 'utf8'),
      threads: readFileSync(resolve(__dirname, '../task-detail/TaskSlackThreads.tsx'), 'utf8'),
      supportSection: readFileSync(resolve(__dirname, '../../ui/collapsible-section.tsx'), 'utf8'),
      associations: readFileSync(resolve(__dirname, '../AssociationsPanel.tsx'), 'utf8'),
      agentRuns: readFileSync(resolve(__dirname, '../AgentRunPanel.tsx'), 'utf8'),
    };

    expect(files.checklist).toContain('className="text-xs font-semibold text-foreground/70 uppercase tracking-wide"');
    expect(files.supportSection).toContain('<SidebarSectionHeader');
    for (const section of [files.relationships, files.externalLinks, files.associations, files.threads]) {
      expect(section).toContain('<CollapsibleSection');
    }
    expect(files.attachments).toContain('className="text-xs font-semibold text-foreground/70 uppercase tracking-wide"');
    expect(files.agentRuns).toContain('className="text-xs font-semibold uppercase tracking-wide text-foreground/70"');
  });

  it('keeps agent runs visible while gating Git activity inside the unified delivery view', () => {
    const panel = readFileSync(resolve(__dirname, '../TaskDetailPanel.tsx'), 'utf8');
    const agentRunPanelIndex = panel.indexOf('<AgentRunPanel');

    expect(agentRunPanelIndex).toBeGreaterThan(-1);
    expect(panel).toContain('showDevelopmentHistory={hasGitIntegration && fieldVis.dev_history}');
    expect(panel).not.toContain('<TaskGitPanel');
  });

  it('uses the shared related-item title typography across tasks and epics', () => {
    const quiet = readFileSync(resolve(__dirname, '../../design-system/quiet.tsx'), 'utf8');
    const relationships = readFileSync(resolve(__dirname, '../TaskRelationshipsSection.tsx'), 'utf8');
    const associations = readFileSync(resolve(__dirname, '../AssociationsPanel.tsx'), 'utf8');
    const externalLinks = readFileSync(resolve(__dirname, '../ExternalLinks.tsx'), 'utf8');
    const taskPanel = readFileSync(resolve(__dirname, '../TaskDetailPanel.tsx'), 'utf8');
    const epicDetail = readFileSync(resolve(__dirname, '../../../pages/pm/EpicDetail.tsx'), 'utf8');

    expect(quiet).toContain("'text-[12.5px] font-medium text-foreground'");
    expect(relationships).toContain('quietRelatedItemTitleClassName');
    expect(associations).toContain('quietRelatedItemTitleClassName');
    expect(externalLinks).toContain('quietRelatedItemTitleClassName');
    expect(taskPanel).toContain('<AssociationsPanel');
    expect(epicDetail).toContain('<AssociationsPanel');
  });
});
