{{- define "esror.name" -}}{{ .Release.Name | trunc 50 | trimSuffix "-" }}{{- end -}}
{{- define "esror.labels" -}}
app.kubernetes.io/name: esror
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- end -}}
{{- define "esror.selector" -}}
app.kubernetes.io/name: esror
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
{{- define "esror.image" -}}
{{- if .Values.image.digest -}}{{ .Values.image.repository }}@{{ .Values.image.digest }}
{{- else -}}{{ .Values.image.repository }}:{{ .Values.image.tag | default .Chart.AppVersion }}{{- end -}}
{{- end -}}
{{- define "esror.secretName" -}}
{{- if .Values.webhook.existingSecret -}}{{ .Values.webhook.existingSecret }}{{- else -}}{{ include "esror.name" . }}-webhook{{- end -}}
{{- end -}}
{{- define "esror.hasWebhook" -}}{{- if or .Values.webhook.url .Values.webhook.existingSecret -}}true{{- end -}}{{- end -}}
