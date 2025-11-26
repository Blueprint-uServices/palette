#!/bin/bash

WORKSPACE_NAME="serviced_ctr"
WORKSPACE_DIR=$(pwd)

usage() { 
	echo "Usage: $0 [-h]" 1>&2
	echo "  Required environment variables:"
	
	if [ -z "${JAEGER_DIAL_ADDR+x}" ]; then
		echo "    JAEGER_DIAL_ADDR (missing)"
	else
		echo "    JAEGER_DIAL_ADDR=$JAEGER_DIAL_ADDR"
	fi
	if [ -z "${SERVICED_HTTP_BIND_ADDR+x}" ]; then
		echo "    SERVICED_HTTP_BIND_ADDR (missing)"
	else
		echo "    SERVICED_HTTP_BIND_ADDR=$SERVICED_HTTP_BIND_ADDR"
	fi
		
	exit 1; 
}

while getopts "h" flag; do
	case $flag in
		*)
		usage
		;;
	esac
done


serviced_proc() {
	cd $WORKSPACE_DIR
	
	if [ -z "${JAEGER_DIAL_ADDR+x}" ]; then
		if ! jaeger_dial_addr; then
			return $?
		fi
	fi

	if [ -z "${SERVICED_HTTP_BIND_ADDR+x}" ]; then
		if ! serviced_http_bind_addr; then
			return $?
		fi
	fi

	run_serviced_proc() {
		
        cd serviced_proc
        ./serviced_proc --jaeger.dial_addr=$JAEGER_DIAL_ADDR --serviced.http.bind_addr=$SERVICED_HTTP_BIND_ADDR &
        SERVICED_PROC=$!
        return $?

	}

	if run_serviced_proc; then
		if [ -z "${SERVICED_PROC+x}" ]; then
			echo "${WORKSPACE_NAME} error starting serviced_proc: function serviced_proc did not set SERVICED_PROC"
			return 1
		else
			echo "${WORKSPACE_NAME} started serviced_proc"
			return 0
		fi
	else
		exitcode=$?
		echo "${WORKSPACE_NAME} aborting serviced_proc due to exitcode ${exitcode} from serviced_proc"
		return $exitcode
	fi
}


run_all() {
	echo "Running serviced_ctr"

	# Check that all necessary environment variables are set
	echo "Required environment variables:"
	missing_vars=0
	if [ -z "${JAEGER_DIAL_ADDR+x}" ]; then
		echo "  JAEGER_DIAL_ADDR (missing)"
		missing_vars=$((missing_vars+1))
	else
		echo "  JAEGER_DIAL_ADDR=$JAEGER_DIAL_ADDR"
	fi
	
	if [ -z "${SERVICED_HTTP_BIND_ADDR+x}" ]; then
		echo "  SERVICED_HTTP_BIND_ADDR (missing)"
		missing_vars=$((missing_vars+1))
	else
		echo "  SERVICED_HTTP_BIND_ADDR=$SERVICED_HTTP_BIND_ADDR"
	fi
		

	if [ "$missing_vars" -gt 0 ]; then
		echo "Aborting due to missing environment variables"
		return 1
	fi

	serviced_proc
	
	wait
}

run_all
