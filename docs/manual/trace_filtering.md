# Trace Filtering

`process` leaves out a trace that is missing part of its request, such as a span whose parent is missing, or a call whose server span never arrived. It lists their ids in `trace_filter.json`, and stops if more than 5% of traces are left out, since the model would then miss part of your system. If you know your traces are this incomplete, raise the limit with `-max_filtered_share`.
