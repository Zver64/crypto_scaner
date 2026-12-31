import { Group, Stack, Text, Title, Tooltip } from "@mantine/core";
import { notifications } from "@mantine/notifications";
import { useSelector } from "@tanstack/react-form";
import { useQueryClient } from "@tanstack/react-query";
import type { ReactNode } from "react";

import {
	getListPriceAlertsQueryKey,
	useCreatePriceAlert,
	useDeletePriceAlert,
	useListPriceAlerts,
	useUpdatePriceAlert,
} from "@/api/generated/api";
import { fieldError, useAppForm } from "@/components/form";
import { PageBlock } from "@/components/page-block";
import { blockPadding } from "@/components/page-block/constants";
import { useUserAccessBlocked } from "@/features/favorites/access-block";
import { invalidateFavoriteQueries } from "@/features/favorites/query-cache";
import { PriceAlertForm } from "@/features/price-alerts/price-alert-form";
import { PriceAlertList } from "@/features/price-alerts/price-alert-list";
import { priceAlertsQueryOptions } from "@/features/price-alerts/query-options";
import { priceTargetSchema } from "@/features/price-alerts/schemas";
import type {
	CurrentPriceSource,
	PriceAlertEditor,
} from "@/features/price-alerts/types";
import { type ApiError, describeApiError } from "@/utils/api-error";

function mutationErrorMessage(error: ApiError | null): string {
	return describeApiError(error, {
		fallback: "The price alert could not be saved.",
		messages: {
			access_denied: "Your Telegram account no longer has access.",
			alert_limit:
				"The maximum number of alerts for this instrument has been reached.",
			alert_not_found: "This alert no longer exists.",
			duplicate_target: "An alert with this target already exists.",
			symbol_not_found: "This instrument is no longer active.",
		},
	});
}

const emptyEditor: PriceAlertEditor = { editingID: undefined, target: "" };

interface PriceAlertsControllerProps {
	currentPrice?: ReactNode;
	priceSource: CurrentPriceSource;
	scope: string;
	symbol: string;
}

export function PriceAlertsController({
	currentPrice,
	priceSource,
	scope,
	symbol,
}: PriceAlertsControllerProps) {
	const queryClient = useQueryClient();
	const accessBlocked = useUserAccessBlocked(scope);
	const query = useListPriceAlerts(symbol, {
		query: priceAlertsQueryOptions(symbol, scope, accessBlocked),
	});
	const form = useAppForm({
		defaultValues: emptyEditor,
		onSubmit: ({ value }) => submit(value),
	});
	// The percent change follows the target as it is typed.
	const values = useSelector(form.store, (state) => state.values);
	// An edited alert that no longer exists leaves the editor empty.
	const editedAlertGone =
		values.editingID !== undefined &&
		query.data !== undefined &&
		!query.data.items.some((alert) => alert.id === values.editingID);
	const editor = editedAlertGone ? emptyEditor : values;
	const refresh = () => {
		void queryClient.invalidateQueries({
			queryKey: getListPriceAlertsQueryKey(symbol),
		});
		invalidateFavoriteQueries(queryClient);
	};
	const complete = () => {
		form.reset();
		refresh();
	};
	const failed = (error: ApiError) => {
		notifications.show({
			color: "red",
			message: mutationErrorMessage(error),
			title: "Price alert failed",
		});
	};
	const createMutation = useCreatePriceAlert({
		mutation: {
			meta: { userScoped: true },
			onError: failed,
			onSuccess: complete,
		},
	});
	const updateMutation = useUpdatePriceAlert({
		mutation: {
			meta: { userScoped: true },
			onError: failed,
			onSuccess: complete,
		},
	});
	const deleteMutation = useDeletePriceAlert({
		mutation: {
			meta: { userScoped: true },
			onError: failed,
			onSuccess: (_response, variables) => {
				if (editor.editingID === variables.alertId) form.reset();
				refresh();
			},
		},
	});
	// The form still holds an edited alert that no longer exists, although the
	// editor shows it empty; submitting it clears the form instead of
	// updating a missing alert.
	const submit = ({ editingID, target }: PriceAlertEditor) => {
		if (editedAlertGone) {
			form.reset();
			return;
		}
		const value = priceTargetSchema.parse(target);
		if (editingID !== undefined) {
			updateMutation.mutate({ alertId: editingID, data: { target: value } });
			return;
		}
		createMutation.mutate({ symbol, data: { target: value } });
	};
	const isSaving = createMutation.isPending || updateMutation.isPending;
	const limitReached =
		query.data !== undefined && query.data.count >= query.data.limit;
	return (
		<PageBlock component="section" p={blockPadding}>
			<Stack gap="md">
				<Group justify="space-between" wrap="nowrap">
					<Title order={2} size="h4">
						Price alerts
					</Title>
					{currentPrice}
				</Group>
				<PriceAlertList
					alerts={query.data?.items ?? []}
					deletingID={
						deleteMutation.isPending
							? deleteMutation.variables?.alertId
							: undefined
					}
					onDelete={(alertId) => deleteMutation.mutate({ alertId })}
					onEdit={(alert) =>
						form.reset(
							{ editingID: alert.id, target: alert.target },
							{ keepDefaultValues: true },
						)
					}
					priceSource={priceSource}
				/>
				{query.isPending && !accessBlocked ? (
					<Text c="dimmed">Loading alerts…</Text>
				) : null}
				{query.isError || accessBlocked ? (
					<Text c="red" size="sm">
						Unable to load price alerts.
					</Text>
				) : null}
				<form.Field
					name="target"
					validators={{
						onSubmit: priceTargetSchema,
					}}
				>
					{(field) => (
						<PriceAlertForm
							isEditing={editor.editingID !== undefined}
							isSaving={isSaving}
							limit={query.data?.limit}
							limitReached={limitReached}
							onCancel={() => form.reset()}
							onSubmit={(event) => {
								event.preventDefault();
								void form.handleSubmit();
							}}
							// Typing over an edited alert that no longer exists also drops
							// its id, so the form holds what the editor shows.
							onTargetChange={(target) => {
								field.handleChange(target);
								if (editedAlertGone) form.setFieldValue("editingID", undefined);
							}}
							priceSource={priceSource}
							renderSubmit={({ label, ...props }) => (
								<form.AppForm>
									<Tooltip label={label}>
										{/* A square as wide as the default button is high. */}
										<form.SubmitButton
											{...props}
											aria-label={label}
											loading={isSaving}
											px={0}
											w={36}
										/>
									</Tooltip>
								</form.AppForm>
							)}
							target={editor.target}
							targetError={
								editedAlertGone
									? undefined
									: fieldError(field.state.meta.errors)
							}
						/>
					)}
				</form.Field>
			</Stack>
		</PageBlock>
	);
}
