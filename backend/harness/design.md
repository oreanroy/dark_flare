The backend expose a path to a file. Which has logs from the application.
And invoes the harness with parse task.

The harness invokes the parsing tool/function.

The prase tool gets the log file. Picks like the ciel(5%,100) log lines from it and passes it to the llm. Which generates a grammar. And then a prser. 
There is a another tool that provides a runtime to test the generated parser agianst the rest of the log lines. And see the percentage of successfully parsed logs. If the percentage is greater than 95% then just.

stick with the generates parser. Or reiterate with passing ciel(5%,100) of fialed log lines. And then rerun the loop.


Templates of what are we looking for. 
We server logs
application logs
Waf logs 
database logs
API GW logs

the harness will have these major tasks.
1) parse
2) generate rules. 