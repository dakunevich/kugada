{{- define "kugada.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "kugada.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{- define "kugada.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "kugada.labels" -}}
helm.sh/chart: {{ include "kugada.chart" . }}
{{ include "kugada.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{- define "kugada.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kugada.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "kugada.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "kugada.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{- define "kugada.normalizedBasePath" -}}
{{- $bp := trim .Values.config.basePath -}}
{{- $bp = trimSuffix "/" $bp -}}
{{- if and (ne $bp "") (not (hasPrefix "/" $bp)) -}}
{{- printf "/%s" $bp -}}
{{- else -}}
{{- $bp -}}
{{- end -}}
{{- end }}
