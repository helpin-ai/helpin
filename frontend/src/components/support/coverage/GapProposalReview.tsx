import { useRef, useState } from "react";
import type { Editor, JSONContent } from "@tiptap/core";
import { DocsEditor } from "@/components/docs/DocsEditor";
import { useDocsBlocks } from "@/hooks/queries/useDocs";
import { Button } from "@/components/ui/button";
import { QuietUnderlineInput } from "@/components/design-system/quiet";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/design-system/quiet-dropdown-select";
import type { DocsCollection, DocsSpace } from "@/lib/docsTypes";
import type {
  CoverageSuggestionReview,
  SupportCoverageGapDetail,
  SupportGapSuggestion,
} from "@/lib/supportCoverageTypes";
import { Loading01Icon } from "@/lib/icons";
import { buildCoverageCollectionOptions } from "./coverageCollectionOptions";

export function GapProposalReview({
  gap,
  suggestion,
  wsSlug,
  spaces,
  collections,
  targetSpaceId,
  targetCollectionId,
  canEdit,
  applying,
  onSpaceChange,
  onCollectionChange,
  onApply,
  onDiscard,
}: {
  gap: SupportCoverageGapDetail;
  suggestion: SupportGapSuggestion;
  wsSlug: string;
  spaces: DocsSpace[];
  collections?: DocsCollection[];
  targetSpaceId: string;
  targetCollectionId: string;
  canEdit: boolean;
  applying: boolean;
  onSpaceChange: (id: string) => void;
  onCollectionChange: (id: string) => void;
  onApply: (
    id: string,
    review?: CoverageSuggestionReview,
  ) => Promise<string | null>;
  onDiscard: (id: string) => void;
}) {
  const [editing, setEditing] = useState(false);
  const [title, setTitle] = useState(suggestion.title);
  const [content, setContent] = useState(suggestion.content as JSONContent);
  const editor = useRef<Editor | null>(null);
  const [documentId, setDocumentId] = useState(
    suggestion.target_document_id || gap.related_articles[0]?.document_id || "",
  );
  const correction = gap.v1_gap_type === "outdated_or_conflicting_article";
  const [route, setRoute] = useState<
    NonNullable<CoverageSuggestionReview["route"]>
  >(
    suggestion.suggestion_type === "replace_block" || (correction && documentId)
      ? "replace_block"
      : suggestion.suggestion_type === "update_article" && !correction
        ? "update_article"
        : "create_article",
  );
  const replacing = route === "replace_block";
  const [selection, setSelection] = useState<{
    id: string;
    revision: number;
  }>();
  const blocks = useDocsBlocks(
    gap.workspace_id,
    canEdit && replacing ? documentId : "",
  );
  const paragraphs = (blocks.data ?? []).filter(
    (block) =>
      block.document_id === documentId &&
      block.type === "paragraph" &&
      !block.deleted_at &&
      block.content_text?.trim() &&
      block.revision > 0,
  );
  const selected = paragraphs.find(
    (block) =>
      block.id === selection?.id && block.revision === selection.revision,
  );
  const spaceId = targetSpaceId || suggestion.target_space_id || "";
  const collectionId = targetSpaceId
    ? targetCollectionId
    : suggestion.target_collection_id || "";
  const collectionOptions = buildCoverageCollectionOptions(
    spaceId,
    collections ?? [],
  );
  const documentTitle =
    gap.related_articles.find((article) => article.document_id === documentId)
      ?.article_title ||
    suggestion.target_document_title ||
    "linked article";
  const validDestination =
    route === "create_article"
      ? Boolean(spaceId)
      : Boolean(documentId) && (!replacing || (selected && !blocks.isError));
  const save = async () => {
    if (!validDestination) return null;
    const saved = await onApply(suggestion.id, {
      route,
      title: title.trim(),
      content: editor.current?.getJSON() ?? content,
      target_document_id: route !== "create_article" ? documentId : undefined,
      block_id: replacing ? selected?.id : undefined,
      revision: replacing ? selected?.revision : undefined,
      target_space_id: route === "create_article" ? spaceId : undefined,
      target_collection_id:
        route === "create_article" ? collectionId : undefined,
    });
    if (!saved && replacing) void blocks.refetch();
    return saved;
  };
  const saveAndOpen = async () => {
    const savedDocumentId = await save();
    if (savedDocumentId)
      window.location.assign(
        `/w/${encodeURIComponent(wsSlug)}/docs/documents/${encodeURIComponent(savedDocumentId)}`,
      );
  };
  return (
    <section
      aria-label="Review proposed fix"
      className="border-t border-border/50 px-5 py-5 sm:px-7"
    >
      <div className="flex items-center justify-between gap-3">
        <h4 className="text-sm font-semibold">Review proposed fix</h4>
        {canEdit && (
          <Button
            variant="ghost"
            size="sm"
            disabled={applying}
            onClick={() => setEditing(!editing)}
          >
            {editing ? "Preview" : "Edit draft"}
          </Button>
        )}
      </div>
      <label
        className="mt-3 block text-xs text-muted-foreground"
        htmlFor={`proposal-title-${suggestion.id}`}
      >
        {route !== "create_article" ? "Proposal title" : "Article title"}
      </label>
      <QuietUnderlineInput
        id={`proposal-title-${suggestion.id}`}
        aria-label={
          route !== "create_article" ? "Proposal title" : "Article title"
        }
        value={title}
        disabled={!canEdit || applying}
        onChange={(event) => setTitle(event.target.value)}
        className="mt-1 w-full text-base font-medium"
      />
      {canEdit && (
        <div className="mt-4 space-y-3">
          <div className="flex flex-wrap items-center gap-3">
            <span className="text-xs text-muted-foreground">Save as</span>
            <Select
              value={route}
              onValueChange={(value) => setRoute(value as typeof route)}
              disabled={applying}
            >
              <SelectTrigger aria-label="Save route" className="w-48">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="create_article">
                  New draft article
                </SelectItem>
                <SelectItem value="replace_block" disabled={!documentId}>
                  Replace a paragraph
                </SelectItem>
                {!correction && (
                  <SelectItem value="update_article" disabled={!documentId}>
                    Additions to an article
                  </SelectItem>
                )}
              </SelectContent>
            </Select>
          </div>
          {route !== "create_article" ? (
            <Select
              value={documentId}
              onValueChange={(id) => {
                setDocumentId(id);
                setSelection(undefined);
              }}
              disabled={applying}
            >
              <SelectTrigger aria-label="Target article" className="w-full">
                <SelectValue placeholder="Choose article">
                  {documentId ? `Article · ${documentTitle}` : undefined}
                </SelectValue>
              </SelectTrigger>
              <SelectContent>
                {gap.related_articles.map((article) => (
                  <SelectItem
                    key={article.document_id}
                    value={article.document_id}
                  >
                    {article.article_title || "Untitled article"}
                  </SelectItem>
                ))}
                {suggestion.target_document_id &&
                  !gap.related_articles.some(
                    (article) =>
                      article.document_id === suggestion.target_document_id,
                  ) && (
                    <SelectItem value={suggestion.target_document_id}>
                      {suggestion.target_document_title || "Suggested article"}
                    </SelectItem>
                  )}
              </SelectContent>
            </Select>
          ) : (
            <div className="flex flex-col gap-2 sm:flex-row">
              <Select
                value={spaceId}
                onValueChange={onSpaceChange}
                disabled={applying}
              >
                <SelectTrigger
                  aria-label="Docs space"
                  className="w-full sm:flex-1"
                >
                  <SelectValue placeholder="Choose docs space" />
                </SelectTrigger>
                <SelectContent>
                  {spaces.map((space) => (
                    <SelectItem key={space.id} value={space.id}>
                      {space.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Select
                value={collectionId || "_root"}
                onValueChange={(value) =>
                  onCollectionChange(value === "_root" ? "" : value)
                }
                disabled={!spaceId || applying}
              >
                <SelectTrigger
                  aria-label="Collection"
                  className="w-full sm:flex-1"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="_root">Space root</SelectItem>
                  {collectionOptions.map((collection) => (
                    <SelectItem key={collection.id} value={collection.id}>
                      {collection.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          {replacing && (
            <div className="space-y-2 text-sm">
              <h5 className="font-medium">Current paragraph</h5>
              {blocks.isLoading ? (
                <p role="status">Loading article…</p>
              ) : blocks.isError ? (
                <p role="alert">
                  Couldn’t load the article.{" "}
                  <Button
                    size="sm"
                    variant="link"
                    onClick={() => void blocks.refetch()}
                  >
                    Try again
                  </Button>
                </p>
              ) : !paragraphs.length ? (
                <p className="text-muted-foreground">
                  This article has no editable paragraphs.{" "}
                  <a
                    className="underline"
                    target="_blank"
                    rel="noopener noreferrer"
                    href={`/w/${encodeURIComponent(wsSlug)}/docs/documents/${encodeURIComponent(documentId)}`}
                  >
                    Open article in Docs
                  </a>
                </p>
              ) : (
                <>
                  <Select
                    value={selected?.id ?? ""}
                    onValueChange={(id) => {
                      const block = paragraphs.find((row) => row.id === id);
                      if (block) setSelection({ id, revision: block.revision });
                    }}
                    disabled={applying}
                  >
                    <SelectTrigger
                      aria-label="Paragraph to replace"
                      className="w-full min-w-0"
                    >
                      <SelectValue placeholder="Choose the paragraph to replace">
                        {selected
                          ? `Paragraph ${paragraphs.indexOf(selected) + 1}`
                          : undefined}
                      </SelectValue>
                    </SelectTrigger>
                    <SelectContent>
                      {paragraphs.map((block, i) => (
                        <SelectItem key={block.id} value={block.id}>
                          {i + 1} · {block.content_text!.slice(0, 110)}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  {selection && !selected && (
                    <p role="alert">
                      This paragraph has changed. Select it again to review the
                      latest wording.
                    </p>
                  )}
                  {selected && (
                    <blockquote className="whitespace-pre-wrap break-words border-l-2 pl-3 leading-6 text-muted-foreground">
                      {selected.content_text}
                    </blockquote>
                  )}
                </>
              )}
              <h5 className="pt-2 font-medium">Proposed replacement</h5>
            </div>
          )}
        </div>
      )}
      <div
        className={
          replacing
            ? `mt-2 ${editing ? "h-52" : "h-28"} min-w-0 overflow-hidden border-y border-border/40`
            : "mt-3 h-[360px] min-w-0 overflow-hidden border-y border-border/40"
        }
        data-coverage-proposal-editor
      >
        <DocsEditor
          showTitle={false}
          showFileMenu={false}
          initialContent={content}
          readOnly={!editing || !canEdit || applying}
          onSave={async (value) => {
            setContent(value);
          }}
          onEditorReady={(value) => {
            editor.current = value;
          }}
          contentWidth="reading"
        />
      </div>
      {suggestion.evidence_summary && (
        <p className="mt-2 text-xs text-muted-foreground">
          Based on: {suggestion.evidence_summary}
        </p>
      )}
      {canEdit && (
        <div className="mt-4 space-y-3">
          <p className="text-xs leading-5 text-muted-foreground">
            {replacing
              ? "Replace only the selected paragraph."
              : route === "update_article"
                ? `Adds these sections to “${documentTitle}”. Existing content is preserved.`
                : "Creates a new draft in the selected location."}{" "}
            Saving keeps this improvement open. Publish separately in Docs.
          </p>
          <div className="flex flex-wrap items-center gap-2">
            <Button
              size="sm"
              disabled={applying || !validDestination || !title.trim()}
              onClick={() => void save()}
            >
              {applying && <Loading01Icon className="animate-spin" />}
              {applying
                ? "Saving…"
                : replacing
                  ? "Save correction"
                  : "Save draft for review"}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              disabled={applying}
              onClick={() => onDiscard(suggestion.id)}
            >
              Discard
            </Button>
            <Button
              variant="link"
              size="sm"
              disabled={applying || !validDestination || !title.trim()}
              onClick={() => void saveAndOpen()}
            >
              Save and open editor
            </Button>
          </div>
        </div>
      )}
    </section>
  );
}
