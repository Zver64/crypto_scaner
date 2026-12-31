import { Button, Group, Loader, Stack, Text } from "@mantine/core";
import { useWindowEvent } from "@mantine/hooks";
import { notifications } from "@mantine/notifications";
import { useQueryClient } from "@tanstack/react-query";
import { useBlocker } from "@tanstack/react-router";
import { startTransition, useRef, useState } from "react";

import {
	getListStrategiesQueryKey,
	type getStrategyCatalogResponseSuccess,
	type listStrategiesResponseSuccess,
	useCreateStrategy,
	useDeleteStrategy,
	useGetStrategyCatalog,
	useListStrategies,
	useSetStrategyEnabled,
	useUpdateStrategy,
} from "@/api/generated/api";
import type { Strategy } from "@/api/generated/models";
import { BlockStack } from "@/components/block-stack";
import { EmptyState } from "@/components/empty-state";
import { PageBlock } from "@/components/page-block";
import { blockPadding } from "@/components/page-block/constants";
import { SidebarLayout } from "@/components/sidebar-layout";
import { useWideLayout } from "@/components/sidebar-layout/use-wide-layout";
import { kindNouns } from "@/features/strategy-settings/constants";
import { StrategyDiscardConfirmation } from "@/features/strategy-settings/strategy-discard-confirmation";
import { StrategyForm } from "@/features/strategy-settings/strategy-form";
import { StrategyFormContent } from "@/features/strategy-settings/strategy-form-content";
import { StrategyRemovalConfirmation } from "@/features/strategy-settings/strategy-removal-confirmation";
import { StrategyRow } from "@/features/strategy-settings/strategy-row";
import type {
	StrategyDraft,
	StrategyFormValues,
	StrategyKind,
} from "@/features/strategy-settings/types";
import { useCanonicalRules } from "@/features/strategy-settings/use-canonical-rules";
import { useStrategyForm } from "@/features/strategy-settings/use-strategy-form";
import {
	newStrategyDraft,
	strategyDraft,
	strategyErrorMessage,
	strategyFormDirty,
	strategyFormValues,
	strategyInput,
	strategyKind,
} from "@/features/strategy-settings/utils";
import type { ApiError } from "@/utils/api-error";

const selectStrategyCatalog = (response: getStrategyCatalogResponseSuccess) =>
	response.data;

const selectStrategiesOfKind =
	(kind: StrategyKind) => (response: listStrategiesResponseSuccess) =>
		response.data.items.filter(
			(strategy) => strategyKind(strategy.rules) === kind,
		);

// One stable select per kind, so the list is filtered again only when the
// strategies change, not on every render.
const selectStrategies = {
	signal: selectStrategiesOfKind("signal"),
	strategy: selectStrategiesOfKind("strategy"),
} satisfies Record<StrategyKind, ReturnType<typeof selectStrategiesOfKind>>;

interface StrategySettingsProps {
	// Whether the page lists the strategies or the signals; each page creates
	// and edits only its own kind.
	kind: StrategyKind;
}

export function StrategySettings({ kind }: StrategySettingsProps) {
	const nouns = kindNouns[kind];
	const wide = useWideLayout();
	const queryClient = useQueryClient();
	const [draft, setDraft] = useState<StrategyDraft>();
	// What waits until the unsaved changes of the open form are discarded:
	// opening another strategy, or closing the form when next is undefined.
	const [pending, setPending] = useState<{
		next: Omit<StrategyDraft, "revision"> | undefined;
	}>();
	const revision = useRef(0);
	const [removing, setRemoving] = useState<Strategy>();
	const strategies = useListStrategies({
		query: {
			retry: false,
			select: selectStrategies[kind],
		},
	});
	const catalog = useGetStrategyCatalog({
		query: {
			retry: false,
			select: selectStrategyCatalog,
		},
	});
	const refresh = () =>
		queryClient.invalidateQueries({ queryKey: getListStrategiesQueryKey() });
	const failed = (error: ApiError) => {
		notifications.show({
			color: "red",
			message: strategyErrorMessage(error),
			title: `${nouns.name} change failed`,
		});
	};
	const createMutation = useCreateStrategy({
		mutation: { onError: failed, onSuccess: refresh },
	});
	const updateMutation = useUpdateStrategy({
		mutation: { onError: failed, onSuccess: refresh },
	});
	const enabledMutation = useSetStrategyEnabled({
		mutation: { onError: failed, onSettled: refresh },
	});
	const deleteMutation = useDeleteStrategy({
		mutation: {
			onError: failed,
			// A removed strategy leaves the editor beside the list.
			onSuccess: (_, { strategyId }) =>
				setDraft((current) =>
					current?.id === strategyId ? undefined : current,
				),
			onSettled: () => {
				setRemoving(undefined);
				return refresh();
			},
		},
	});

	const submit = (values: StrategyFormValues) => {
		if (!draft) return;
		const input = strategyInput(values, draft.signal);
		if (!input) return;
		// A finished save closes the form it came from, not one opened since.
		const saved = draft.revision;
		const close = () =>
			setDraft((current) =>
				current?.revision === saved ? undefined : current,
			);
		if (draft.id === undefined) {
			createMutation.mutate(
				{ data: { ...input, enabled: true } },
				{ onSuccess: close },
			);
		} else {
			updateMutation.mutate(
				{ data: input, strategyId: draft.id },
				{ onSuccess: close },
			);
		}
	};
	// The fields of the open draft, reset to its values when it opens. This
	// page subscribes to none of them, so edits never render it.
	const form = useStrategyForm(draft?.values, submit);
	const unsaved = () =>
		draft !== undefined &&
		strategyFormDirty(
			draft.values,
			strategyFormValues(form.state.values),
			draft.signal,
		);
	const isSaving = createMutation.isPending || updateMutation.isPending;
	const show = (next: Omit<StrategyDraft, "revision"> | undefined) => {
		if (!next) {
			setDraft(undefined);
			return;
		}
		revision.current += 1;
		form.reset(next.values);
		setDraft({ ...next, revision: revision.current });
	};
	// Opening another strategy or closing the form would silently drop unsaved
	// changes, so it asks first. A form that is saving stays open.
	const open = (next: Omit<StrategyDraft, "revision"> | undefined) => {
		if (isSaving) return;
		if (unsaved()) {
			// A transition renders the dialog after the current event: rendered
			// during it, the dialog would close on the same Escape press.
			startTransition(() => setPending({ next }));
		} else {
			show(next);
		}
	};
	const openingMutation = useCanonicalRules((strategy, rules) =>
		open(strategyDraft(strategy, rules)),
	);
	// Leaving the page asks about unsaved changes, and waits for a save to end.
	const navigation = useBlocker({
		enableBeforeUnload: false,
		shouldBlockFn: () => !isSaving && unsaved(),
		withResolver: true,
	});
	useBlocker({
		disabled: !isSaving,
		enableBeforeUnload: false,
		shouldBlockFn: () => true,
	});
	// The browser warns before closing or reloading the tab. Not through the
	// blockers: after a history.back() the router skips its next warning.
	useWindowEvent("beforeunload", (event) => {
		if (isSaving || unsaved()) event.preventDefault();
	});

	if (strategies.isPending || catalog.isPending) {
		return (
			<PageBlock p={blockPadding}>
				<Loader aria-label={`Loading ${nouns.many}`} />
			</PageBlock>
		);
	}
	if (strategies.isLoadingError || catalog.isLoadingError) {
		return (
			<PageBlock p={blockPadding}>
				<Text c="red" size="sm">
					{`${nouns.title} could not be loaded.`}
				</Text>
			</PageBlock>
		);
	}
	const confirmingDiscard =
		pending !== undefined || navigation.status === "blocked";
	// Rows wait for saves too, so a strategy is not deleted while it saves.
	const busy =
		enabledMutation.isPending ||
		deleteMutation.isPending ||
		openingMutation.isPending ||
		isSaving;
	// Rules need a period and something to read on it.
	const empty =
		catalog.data.intervals.length === 0 ||
		(catalog.data.candle_fields.length === 0 &&
			catalog.data.indicator_types.length === 0);
	const close = () => {
		// An Escape press in the dialog also reaches the form below it.
		if (confirmingDiscard) return;
		open(undefined);
	};
	const list = (
		<BlockStack>
			<PageBlock p={blockPadding}>
				<Stack gap="sm">
					{strategies.data.length === 0 ? (
						<Text c="dimmed" size="sm">
							{`No ${nouns.many} yet.`}
						</Text>
					) : null}
					{empty ? (
						<Text c="dimmed" size="sm">
							Add indicators first.
						</Text>
					) : null}
					{/* Full width on phones and in the sidebar. */}
					<Group grow>
						<Button
							disabled={empty || isSaving}
							onClick={() => open(newStrategyDraft(kind))}
						>
							{`Add ${nouns.one}`}
						</Button>
					</Group>
				</Stack>
			</PageBlock>
			{strategies.data.map((strategy) => (
				<StrategyRow
					disabled={busy}
					key={strategy.id}
					onDelete={() => setRemoving(strategy)}
					onEdit={() =>
						openingMutation.mutate(strategy, {
							onError: (error) =>
								notifications.show({
									color: "red",
									message: strategyErrorMessage(error),
									title: `${nouns.name} could not be opened`,
								}),
						})
					}
					onEnabledChange={(enabled) =>
						enabledMutation.mutate({
							data: { enabled },
							strategyId: strategy.id,
						})
					}
					selected={wide && draft?.id === strategy.id}
					strategy={strategy}
				/>
			))}
		</BlockStack>
	);
	const confirmations = (
		<>
			<StrategyDiscardConfirmation
				onCancel={() => {
					navigation.reset?.();
					setPending(undefined);
				}}
				onConfirm={() => {
					navigation.proceed?.();
					if (pending) show(pending.next);
					setPending(undefined);
				}}
				opened={confirmingDiscard}
			/>
			<StrategyRemovalConfirmation
				isPending={deleteMutation.isPending}
				name={removing?.name}
				noun={nouns.one}
				onCancel={() => setRemoving(undefined)}
				onConfirm={() => {
					if (removing) deleteMutation.mutate({ strategyId: removing.id });
				}}
			/>
		</>
	);
	// Phones edit a strategy in a full-screen form over the list; wide
	// screens keep the list in the sidebar and edit beside it.
	if (!wide) {
		return (
			<>
				{list}
				<StrategyForm
					draft={draft}
					isSaving={isSaving}
					onCancel={close}
					catalog={catalog.data}
					form={form}
				/>
				{confirmations}
			</>
		);
	}
	return (
		<SidebarLayout sidebar={list} sidebarPosition="start">
			{draft ? (
				<PageBlock p={blockPadding}>
					<Stack gap="md">
						<StrategyFormContent
							draft={draft}
							isSaving={isSaving}
							key={draft.revision}
							onCancel={close}
							catalog={catalog.data}
							form={form}
						/>
					</Stack>
				</PageBlock>
			) : (
				<EmptyState
					description={`Choose a ${nouns.one} to edit, or add one.`}
					fillHeight
					title={`No ${nouns.one} open`}
				/>
			)}
			{confirmations}
		</SidebarLayout>
	);
}
